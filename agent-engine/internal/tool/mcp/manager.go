package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/agent-platform/agent-engine/internal/metrics"
	"github.com/agent-platform/agent-engine/internal/tool"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// Manager 管理 MCP session，并将发现的工具以 mcp__server__tool 注册进 Registry。
// 执行仍走现有 Executor / toolinv（UNKNOWN 禁盲目重试；副作用超时标 UNKNOWN）。
type Manager struct {
	registry *tool.Registry

	mu       sync.Mutex
	sessions map[string]*managedServer
}

func NewManager(registry *tool.Registry) *Manager {
	return &Manager{
		registry: registry,
		sessions: make(map[string]*managedServer),
	}
}

// AttachStdio 拉起 stdio Server、发现工具并注册到 Registry。
// 若 cfg.Supervise=true，启动健康巡检 / 崩溃拉起 / 熔断。
func (m *Manager) AttachStdio(ctx context.Context, cfg StdioConfig) error {
	sess, err := ConnectStdio(ctx, cfg)
	if err != nil {
		metrics.MCPAttachTotal.WithLabelValues("stdio", "error").Inc()
		return err
	}
	cfgCopy := cfg
	if err := m.attachSession(ctx, sess, &cfgCopy, "stdio"); err != nil {
		_ = sess.Close()
		return err
	}
	return nil
}

// AttachHTTP 连接 Streamable HTTP MCP Server 并注册工具。
func (m *Manager) AttachHTTP(ctx context.Context, cfg HTTPConfig) error {
	sess, err := ConnectHTTP(ctx, cfg)
	if err != nil {
		metrics.MCPAttachTotal.WithLabelValues("streamable_http", "error").Inc()
		return err
	}
	if err := m.attachSession(ctx, sess, nil, "streamable_http"); err != nil {
		_ = sess.Close()
		return err
	}
	return nil
}

// AttachSession 将已连接 Session（含测试 in-memory）并入 Registry。
func (m *Manager) AttachSession(ctx context.Context, sess *Session) error {
	if sess == nil {
		return fmt.Errorf("session 不能为空")
	}
	return m.attachSession(ctx, sess, nil, "session")
}

func (m *Manager) attachSession(ctx context.Context, sess *Session, stdioCfg *StdioConfig, transport string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.sessions[sess.Name()]; exists {
		metrics.MCPAttachTotal.WithLabelValues(transport, "error").Inc()
		return fmt.Errorf("MCP server %q 已接入", sess.Name())
	}
	names, err := m.registerToolsLocked(ctx, sess)
	if err != nil {
		metrics.MCPAttachTotal.WithLabelValues(transport, "error").Inc()
		return err
	}
	ms := &managedServer{
		session:   sess,
		toolNames: names,
		stdioCfg:  stdioCfg,
		state:     StateHealthy,
	}
	m.sessions[sess.Name()] = ms
	m.startSuperviseLocked(sess.Name(), ms)
	metrics.MCPAttachTotal.WithLabelValues(transport, "ok").Inc()
	m.refreshServerGaugesLocked()
	slog.Info("mcp_attached", "server", sess.Name(), "tools", len(names),
		"transport", transport, "supervise", stdioCfg != nil && stdioCfg.Supervise)
	return nil
}

// Detach 注销该 server 下全部工具并关闭 session。
func (m *Manager) Detach(server string) error {
	m.mu.Lock()
	ms, ok := m.sessions[server]
	if !ok {
		m.mu.Unlock()
		return fmt.Errorf("MCP server %q 未接入", server)
	}
	delete(m.sessions, server)
	for _, name := range ms.toolNames {
		m.registry.Unregister(name)
	}
	m.refreshServerGaugesLocked()
	m.mu.Unlock()

	m.stopSuperviseAndWait(ms)
	ms.state = StateDetached
	metrics.MCPDetachTotal.Inc()
	return ms.session.Close()
}

// Health 对已接入 server 做健康检查。
func (m *Manager) Health(ctx context.Context, server string) error {
	m.mu.Lock()
	ms, ok := m.sessions[server]
	m.mu.Unlock()
	if !ok {
		return fmt.Errorf("MCP server %q 未接入", server)
	}
	err := ms.session.Health(ctx)
	if err != nil {
		metrics.MCPHealthCheckTotal.WithLabelValues("error").Inc()
		return err
	}
	metrics.MCPHealthCheckTotal.WithLabelValues("ok").Inc()
	return nil
}

// Refresh 重新 ListTools 并同步 Registry（上线新工具 / 下线消失工具，无需重启 Engine）。
func (m *Manager) Refresh(ctx context.Context, server string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	ms, ok := m.sessions[server]
	if !ok {
		return fmt.Errorf("MCP server %q 未接入", server)
	}
	for _, name := range ms.toolNames {
		m.registry.Unregister(name)
	}
	names, err := m.registerToolsLocked(ctx, ms.session)
	if err != nil {
		ms.toolNames = nil
		return err
	}
	ms.toolNames = names
	return nil
}

// Close 关闭全部 session 并清理 Registry。
func (m *Manager) Close() error {
	m.mu.Lock()
	all := make([]*managedServer, 0, len(m.sessions))
	for name, ms := range m.sessions {
		for _, tname := range ms.toolNames {
			m.registry.Unregister(tname)
		}
		all = append(all, ms)
		delete(m.sessions, name)
	}
	m.refreshServerGaugesLocked()
	m.mu.Unlock()

	var first error
	for _, ms := range all {
		m.stopSuperviseAndWait(ms)
		if err := ms.session.Close(); err != nil && first == nil {
			first = err
		}
		metrics.MCPDetachTotal.Inc()
	}
	return first
}

func (m *Manager) refreshServerGaugesLocked() {
	counts := map[ServerState]float64{
		StateHealthy:     0,
		StateUnhealthy:   0,
		StateRestarting:  0,
		StateCircuitOpen: 0,
	}
	for _, ms := range m.sessions {
		counts[ms.state]++
	}
	for st, n := range counts {
		metrics.MCPServers.WithLabelValues(string(st)).Set(n)
	}
}

func (m *Manager) registerToolsLocked(ctx context.Context, sess *Session) ([]string, error) {
	tools, err := sess.ListTools(ctx)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, t := range tools {
		if t == nil || t.Name == "" {
			continue
		}
		qualified, err := QualifiedName(sess.Name(), t.Name)
		if err != nil {
			return nil, err
		}
		def := definitionFromMCP(sess.Name(), qualified, t, sess.callTimeout)
		remote := t.Name
		handler := makeHandler(sess, remote)
		m.registry.Register(&tool.Tool{Def: def, Handler: handler})
		names = append(names, qualified)
	}
	return names, nil
}

func definitionFromMCP(server, qualified string, t *mcpsdk.Tool, callTimeout time.Duration) tool.Definition {
	schema, _ := json.Marshal(t.InputSchema)
	if len(schema) == 0 || string(schema) == "null" {
		schema, _ = json.Marshal(map[string]any{"type": "object", "properties": map[string]any{}})
	}
	readOnly := false
	if t.Annotations != nil {
		readOnly = t.Annotations.ReadOnlyHint
	}
	timeoutMs := int(callTimeout / time.Millisecond)
	if timeoutMs <= 0 {
		timeoutMs = int(defaultCallTimeout / time.Millisecond)
	}
	desc := t.Description
	if desc == "" && t.Title != "" {
		desc = t.Title
	}
	return tool.Definition{
		Name:        qualified,
		Description: desc,
		Type:        "mcp",
		Schema:      schema,
		TimeoutMs:   timeoutMs,
		ReadOnly:    readOnly,
		McpServer:   server,
	}
}

func makeHandler(sess *Session, remoteName string) tool.Handler {
	return func(ctx context.Context, arguments json.RawMessage) (string, error) {
		return sess.CallRemote(ctx, remoteName, arguments)
	}
}

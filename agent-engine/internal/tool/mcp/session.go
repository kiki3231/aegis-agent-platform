package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	defaultHealthTimeout = 5 * time.Second
	defaultCallTimeout   = 30 * time.Second
)

// ErrCircuitOpen MCP server 熔断开路；调用方应得到确定失败，禁止盲目重试副作用。
var ErrCircuitOpen = errors.New("mcp circuit open")

// ErrProtocolIncompatible 握手/协议不兼容的确定结果。
var ErrProtocolIncompatible = errors.New("mcp protocol incompatible or handshake failed")

// StdioConfig 本地 MCP Server（stdio / CommandTransport）配置。
type StdioConfig struct {
	// Name 逻辑 server 名，用于 mcp__{Name}__{tool} 与 Resolve(mcpServers)。
	Name string
	// Command 可执行文件路径；Args 为参数。
	Command string
	Args    []string
	Env     []string // 追加到进程环境；空则继承当前环境
	Dir     string
	// HealthTimeout 健康检查（ListTools）超时；零值用默认。
	HealthTimeout time.Duration
	// DefaultTimeout 工具调用默认超时（写入 Definition.TimeoutMs）；零值 30s。
	DefaultTimeout time.Duration
	// Supervise 为 true 时由 Manager 做健康巡检、崩溃拉起与连续失败熔断。
	Supervise bool
	// Restart 熔断/拉起策略；Supervise=true 时生效。
	Restart RestartPolicy
}

// RestartPolicy stdio 监督策略。
type RestartPolicy struct {
	// MaxConsecutiveFailures 连续失败达阈值后开路；默认 3。
	MaxConsecutiveFailures int
	// HealthInterval 巡检间隔；默认 2s。
	HealthInterval time.Duration
	// RestartBackoff 拉起前等待；默认 200ms。
	RestartBackoff time.Duration
	// OpenTimeout 开路后冷却再半开探测；零值默认 10s；负数表示永久开路直至 ResetCircuit/Detach。
	OpenTimeout time.Duration
}

func (p RestartPolicy) withDefaults() RestartPolicy {
	if p.MaxConsecutiveFailures < 1 {
		p.MaxConsecutiveFailures = 3
	}
	if p.HealthInterval <= 0 {
		p.HealthInterval = 2 * time.Second
	}
	if p.RestartBackoff <= 0 {
		p.RestartBackoff = 200 * time.Millisecond
	}
	if p.OpenTimeout == 0 {
		p.OpenTimeout = 10 * time.Second
	}
	return p
}

// Session 已连接的 MCP client session（stdio / streamable-http / in-memory）。
type Session struct {
	name          string
	healthTimeout time.Duration
	callTimeout   time.Duration

	mu      sync.Mutex
	session *mcpsdk.ClientSession
	closed  bool

	circuitOpen atomic.Bool
}

// ConnectStdio 使用官方 SDK CommandTransport 拉起子进程并完成协议握手。
// 子进程生命周期由 Session.Close 管理，不绑定 connect 的 ctx（避免握手结束后被误杀）。
func ConnectStdio(ctx context.Context, cfg StdioConfig) (*Session, error) {
	if err := validateSegment("server", cfg.Name); err != nil {
		return nil, err
	}
	if strings.TrimSpace(cfg.Command) == "" {
		return nil, fmt.Errorf("MCP server %q: command 不能为空", cfg.Name)
	}
	cmd := exec.Command(cfg.Command, cfg.Args...)
	// 过滤平台敏感环境变量，避免第三方 stdio MCP 子进程读取核心密钥
	baseEnv := filterSensitiveEnv(cmd.Environ())
	if len(cfg.Env) > 0 {
		cmd.Env = append(baseEnv, cfg.Env...)
	} else {
		cmd.Env = baseEnv
	}
	if cfg.Dir != "" {
		cmd.Dir = cfg.Dir
	}
	client := mcpsdk.NewClient(&mcpsdk.Implementation{
		Name:    "aegis-agent-engine",
		Version: "0.5.0-stage5",
	}, nil)
	transport := &mcpsdk.CommandTransport{Command: cmd}
	cs, err := client.Connect(ctx, transport, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrProtocolIncompatible, err)
	}
	return newSession(cfg.Name, cs, cfg.HealthTimeout, cfg.DefaultTimeout), nil
}

func filterSensitiveEnv(env []string) []string {
	blockedPrefixes := []string{
		"LLM_API_KEY=",
		"EMBED_API_KEY=",
		"JWT_SECRET=",
		"POSTGRES_DSN=",
		"POSTGRES_PASSWORD=",
		"DEV_ADMIN_PASSWORD=",
		"DEV_DEVELOPER_PASSWORD=",
		"DEV_VIEWER_PASSWORD=",
	}
	out := make([]string, 0, len(env))
	for _, entry := range env {
		upper := strings.ToUpper(entry)
		blocked := false
		for _, p := range blockedPrefixes {
			if strings.HasPrefix(upper, p) {
				blocked = true
				break
			}
		}
		if !blocked {
			out = append(out, entry)
		}
	}
	return out
}

// ConnectTransport 供测试或非 stdio transport（如 InMemory）接入。
func ConnectTransport(ctx context.Context, serverName string, transport mcpsdk.Transport, healthTimeout, callTimeout time.Duration) (*Session, error) {
	if err := validateSegment("server", serverName); err != nil {
		return nil, err
	}
	if transport == nil {
		return nil, fmt.Errorf("MCP transport 不能为空")
	}
	client := mcpsdk.NewClient(&mcpsdk.Implementation{
		Name:    "aegis-agent-engine",
		Version: "0.5.0-stage5",
	}, nil)
	cs, err := client.Connect(ctx, transport, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrProtocolIncompatible, err)
	}
	return newSession(serverName, cs, healthTimeout, callTimeout), nil
}

func newSession(name string, cs *mcpsdk.ClientSession, healthTimeout, callTimeout time.Duration) *Session {
	if healthTimeout <= 0 {
		healthTimeout = defaultHealthTimeout
	}
	if callTimeout <= 0 {
		callTimeout = defaultCallTimeout
	}
	return &Session{
		name:          name,
		session:       cs,
		healthTimeout: healthTimeout,
		callTimeout:   callTimeout,
	}
}

// Name 返回逻辑 server 名。
func (s *Session) Name() string { return s.name }

// SetCircuitOpen 由监督器标记熔断状态。
func (s *Session) SetCircuitOpen(open bool) { s.circuitOpen.Store(open) }

// CircuitOpen 是否处于熔断开路。
func (s *Session) CircuitOpen() bool { return s.circuitOpen.Load() }

// Close 关闭 session（会终止 stdio 子进程）。
func (s *Session) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	if s.session == nil {
		return nil
	}
	return s.session.Close()
}

// takeClient 取出底层 ClientSession 所有权（供监督器迁移到稳定 Session 对象）。
func (s *Session) takeClient() *mcpsdk.ClientSession {
	s.mu.Lock()
	defer s.mu.Unlock()
	cs := s.session
	s.session = nil
	s.closed = true
	return cs
}

// swapClient 替换底层 ClientSession（崩溃拉起后）；旧 session 会被 Close。
func (s *Session) swapClient(cs *mcpsdk.ClientSession) {
	s.mu.Lock()
	old := s.session
	s.session = cs
	s.closed = cs == nil
	s.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}
}

func (s *Session) client() (*mcpsdk.ClientSession, error) {
	if s.circuitOpen.Load() {
		return nil, fmt.Errorf("%w: server %q", ErrCircuitOpen, s.name)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.session == nil {
		return nil, fmt.Errorf("MCP server %q 已关闭", s.name)
	}
	return s.session, nil
}

// Health 短超时 ListTools；失败则视为不健康（断线/崩溃/协议异常）。
func (s *Session) Health(ctx context.Context) error {
	cs, err := s.client()
	if err != nil {
		return err
	}
	hctx, cancel := context.WithTimeout(ctx, s.healthTimeout)
	defer cancel()
	_, err = cs.ListTools(hctx, nil)
	if err != nil {
		return fmt.Errorf("MCP server %q 健康检查失败: %w", s.name, err)
	}
	return nil
}

// ListTools 发现远端工具定义。
func (s *Session) ListTools(ctx context.Context) ([]*mcpsdk.Tool, error) {
	cs, err := s.client()
	if err != nil {
		return nil, err
	}
	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("MCP ListTools(%s): %w", s.name, err)
	}
	if res == nil {
		return nil, nil
	}
	return res.Tools, nil
}

// CallRemote 按远端原始工具名调用；超时由 ctx 控制（Executor 会再包一层）。
func (s *Session) CallRemote(ctx context.Context, remoteName string, arguments json.RawMessage) (string, error) {
	cs, err := s.client()
	if err != nil {
		return "", err
	}
	var args any
	if len(arguments) > 0 && string(arguments) != "null" {
		if err := json.Unmarshal(arguments, &args); err != nil {
			return "", fmt.Errorf("MCP 工具参数不是合法 JSON: %w", err)
		}
	}
	res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      remoteName,
		Arguments: args,
	})
	if err != nil {
		return "", fmt.Errorf("MCP CallTool(%s/%s): %w", s.name, remoteName, err)
	}
	return formatCallResult(res)
}

func formatCallResult(res *mcpsdk.CallToolResult) (string, error) {
	if res == nil {
		return "", fmt.Errorf("MCP CallTool 返回空结果")
	}
	var out string
	if res.StructuredContent != nil {
		b, err := json.Marshal(res.StructuredContent)
		if err != nil {
			return "", fmt.Errorf("MCP structured 结果序列化失败: %w", err)
		}
		out = string(b)
	} else {
		var texts []string
		for _, c := range res.Content {
			switch v := c.(type) {
			case *mcpsdk.TextContent:
				texts = append(texts, v.Text)
			default:
				b, err := json.Marshal(c)
				if err != nil {
					texts = append(texts, fmt.Sprintf("%v", c))
				} else {
					texts = append(texts, string(b))
				}
			}
		}
		out = strings.Join(texts, "\n")
	}
	if res.IsError {
		if out == "" {
			out = "mcp tool reported error"
		}
		return out, fmt.Errorf("%s", out)
	}
	if out == "" {
		out = "{}"
	}
	return out, nil
}

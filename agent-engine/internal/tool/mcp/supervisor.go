package mcp

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/agent-platform/agent-engine/internal/metrics"
)

// ServerState MCP 接入状态（断线/崩溃/熔断均有确定结果）。
type ServerState string

const (
	StateHealthy     ServerState = "healthy"
	StateUnhealthy   ServerState = "unhealthy"
	StateRestarting  ServerState = "restarting"
	StateCircuitOpen ServerState = "circuit_open"
	StateDetached    ServerState = "detached"
)

type managedServer struct {
	session   *Session
	toolNames []string
	stdioCfg  *StdioConfig
	state     ServerState
	failures  int
	openedAt  time.Time

	stopSupervise context.CancelFunc
	superviseWG   sync.WaitGroup
}

func (m *Manager) startSuperviseLocked(name string, ms *managedServer) {
	if ms.stdioCfg == nil || !ms.stdioCfg.Supervise {
		return
	}
	if ms.stopSupervise != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	ms.stopSupervise = cancel
	ms.superviseWG.Add(1)
	go func() {
		defer ms.superviseWG.Done()
		m.superviseLoop(ctx, name)
	}()
}

func (m *Manager) stopSuperviseAndWait(ms *managedServer) {
	if ms == nil {
		return
	}
	if ms.stopSupervise != nil {
		ms.stopSupervise()
		ms.stopSupervise = nil
	}
	ms.superviseWG.Wait()
}

func (m *Manager) superviseLoop(ctx context.Context, name string) {
	tickerInterval := 2 * time.Second
	m.mu.Lock()
	if ms, ok := m.sessions[name]; ok && ms.stdioCfg != nil {
		tickerInterval = ms.stdioCfg.Restart.withDefaults().HealthInterval
	}
	m.mu.Unlock()

	ticker := time.NewTicker(tickerInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.superviseTick(ctx, name)
		}
	}
}

func (m *Manager) superviseTick(ctx context.Context, name string) {
	m.mu.Lock()
	ms, ok := m.sessions[name]
	if !ok || ms.stdioCfg == nil {
		m.mu.Unlock()
		return
	}
	policy := ms.stdioCfg.Restart.withDefaults()
	cfg := *ms.stdioCfg
	sess := ms.session

	if ms.state == StateCircuitOpen {
		if policy.OpenTimeout < 0 {
			sess.SetCircuitOpen(true)
			m.mu.Unlock()
			return
		}
		if time.Since(ms.openedAt) < policy.OpenTimeout {
			sess.SetCircuitOpen(true)
			m.mu.Unlock()
			return
		}
		ms.state = StateRestarting
		sess.SetCircuitOpen(false)
		slog.Info("mcp_circuit_half_open", "server", name)
	}
	m.mu.Unlock()

	if err := sess.Health(ctx); err == nil {
		metrics.MCPHealthCheckTotal.WithLabelValues("ok").Inc()
		m.mu.Lock()
		if cur, ok := m.sessions[name]; ok {
			cur.failures = 0
			cur.state = StateHealthy
			cur.session.SetCircuitOpen(false)
			m.refreshServerGaugesLocked()
		}
		m.mu.Unlock()
		return
	}
	metrics.MCPHealthCheckTotal.WithLabelValues("error").Inc()

	slog.Warn("mcp_unhealthy", "server", name)
	m.markState(name, StateUnhealthy)

	select {
	case <-ctx.Done():
		return
	case <-time.After(policy.RestartBackoff):
	}

	m.markState(name, StateRestarting)
	if err := m.reconnectStdio(ctx, name, cfg); err != nil {
		metrics.MCPRestartTotal.WithLabelValues("error").Inc()
		m.recordRestartFailure(name, policy, err)
		return
	}
	metrics.MCPRestartTotal.WithLabelValues("ok").Inc()
	slog.Info("mcp_restarted", "server", name)
}

func (m *Manager) reconnectStdio(ctx context.Context, name string, cfg StdioConfig) error {
	newSess, err := ConnectStdio(ctx, cfg)
	if err != nil {
		return err
	}
	cs := newSess.takeClient()
	_ = newSess.Close()

	m.mu.Lock()
	cur, ok := m.sessions[name]
	if !ok {
		m.mu.Unlock()
		if cs != nil {
			_ = cs.Close()
		}
		return fmt.Errorf("MCP server %q 已卸载", name)
	}
	cur.session.swapClient(cs)
	sess := cur.session
	m.mu.Unlock()

	defs, err := m.fetchToolDefs(ctx, sess)
	if err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok = m.sessions[name]
	if !ok {
		return fmt.Errorf("MCP server %q 已卸载", name)
	}
	for _, tname := range cur.toolNames {
		m.registry.Unregister(tname)
	}
	cur.toolNames = m.installToolDefsLocked(defs)
	cur.failures = 0
	cur.state = StateHealthy
	cur.session.SetCircuitOpen(false)
	m.refreshServerGaugesLocked()
	return nil
}

func (m *Manager) markState(name string, st ServerState) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if cur, ok := m.sessions[name]; ok {
		cur.state = st
		m.refreshServerGaugesLocked()
	}
}

func (m *Manager) recordRestartFailure(name string, policy RestartPolicy, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.sessions[name]
	if !ok {
		return
	}
	cur.failures++
	slog.Warn("mcp_restart_failed", "server", name, "failures", cur.failures, "err", err)
	if cur.failures >= policy.MaxConsecutiveFailures {
		cur.state = StateCircuitOpen
		cur.openedAt = time.Now()
		cur.session.SetCircuitOpen(true)
		metrics.MCPCircuitOpenTotal.Inc()
		slog.Error("mcp_circuit_open", "server", name, "failures", cur.failures)
	} else {
		cur.state = StateUnhealthy
	}
	m.refreshServerGaugesLocked()
}

// State 返回接入状态；未接入为 StateDetached。
func (m *Manager) State(server string) ServerState {
	m.mu.Lock()
	defer m.mu.Unlock()
	ms, ok := m.sessions[server]
	if !ok {
		return StateDetached
	}
	return ms.state
}

// ResetCircuit 手动复位熔断并允许再次拉起。
func (m *Manager) ResetCircuit(server string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	ms, ok := m.sessions[server]
	if !ok {
		return fmt.Errorf("MCP server %q 未接入", server)
	}
	ms.failures = 0
	ms.state = StateUnhealthy
	ms.session.SetCircuitOpen(false)
	slog.Info("mcp_circuit_reset", "server", server)
	return nil
}

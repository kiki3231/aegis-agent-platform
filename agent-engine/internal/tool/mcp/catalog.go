package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// ServerSpec etcd / Admin 同步的 MCP Server 配置（权威在 PG，etcd 为派生视图）。
type ServerSpec struct {
	Name       string          `json:"name"`
	Transport  string          `json:"transport"` // stdio | streamable_http（sse 仅兼容拒绝）
	Endpoint   string          `json:"endpoint"`  // stdio: 命令路径；http: URL
	Args       []string        `json:"args,omitempty"`
	Env        []string        `json:"env,omitempty"`
	Dir        string          `json:"dir,omitempty"`
	Status     string          `json:"status"` // active | inactive
	Supervise  bool            `json:"supervise,omitempty"`
	AuthConfig json.RawMessage `json:"auth_config,omitempty"`
	// DisableStandaloneSSE 仅 streamable_http 有效。
	DisableStandaloneSSE bool `json:"disable_standalone_sse,omitempty"`
}

// ParseServerSpec 解析 etcd 载荷。
func ParseServerSpec(data []byte) (ServerSpec, error) {
	var s ServerSpec
	if err := json.Unmarshal(data, &s); err != nil {
		return s, fmt.Errorf("mcp server spec: %w", err)
	}
	s.Name = strings.TrimSpace(s.Name)
	s.Transport = strings.ToLower(strings.TrimSpace(s.Transport))
	s.Status = strings.ToLower(strings.TrimSpace(s.Status))
	if s.Status == "" {
		s.Status = "inactive"
	}
	if s.Name == "" {
		return s, fmt.Errorf("mcp server spec: name 必填")
	}
	return s, nil
}

// ApplySpec 按配置动态接入/卸载（无需重启 Engine）。
// inactive 或未知 transport → Detach；active → Attach/重建。
func (m *Manager) ApplySpec(ctx context.Context, spec ServerSpec) error {
	if err := validateSegment("server", spec.Name); err != nil {
		return err
	}
	if spec.Status != "active" {
		if m.State(spec.Name) == StateDetached {
			return nil
		}
		return m.Detach(spec.Name)
	}

	switch spec.Transport {
	case "stdio":
		return m.applyStdio(ctx, spec)
	case "streamable_http", "http":
		return m.applyHTTP(ctx, spec)
	case "sse":
		// 旧 HTTP+SSE 不作为主方案：给出确定失败，避免静默半接入
		if m.State(spec.Name) != StateDetached {
			_ = m.Detach(spec.Name)
		}
		return fmt.Errorf("MCP server %q: transport=sse 已弃用主路径，请改用 streamable_http", spec.Name)
	default:
		if m.State(spec.Name) != StateDetached {
			_ = m.Detach(spec.Name)
		}
		return fmt.Errorf("MCP server %q: 不支持的 transport %q", spec.Name, spec.Transport)
	}
}

func (m *Manager) applyStdio(ctx context.Context, spec ServerSpec) error {
	if strings.TrimSpace(spec.Endpoint) == "" {
		return fmt.Errorf("MCP server %q: stdio endpoint(命令) 不能为空", spec.Name)
	}
	if m.State(spec.Name) != StateDetached {
		if err := m.Detach(spec.Name); err != nil {
			return err
		}
	}
	return m.AttachStdio(ctx, StdioConfig{
		Name:           spec.Name,
		Command:        spec.Endpoint,
		Args:           spec.Args,
		Env:            spec.Env,
		Dir:            spec.Dir,
		Supervise:      spec.Supervise,
		HealthTimeout:  defaultHealthTimeout,
		DefaultTimeout: defaultCallTimeout,
	})
}

func (m *Manager) applyHTTP(ctx context.Context, spec ServerSpec) error {
	if strings.TrimSpace(spec.Endpoint) == "" {
		return fmt.Errorf("MCP server %q: http endpoint 不能为空", spec.Name)
	}
	if m.State(spec.Name) != StateDetached {
		if err := m.Detach(spec.Name); err != nil {
			return err
		}
	}
	zero := 0
	return m.AttachHTTP(ctx, HTTPConfig{
		Name:                 spec.Name,
		Endpoint:             spec.Endpoint,
		DisableStandaloneSSE: spec.DisableStandaloneSSE,
		MaxRetries:           &zero,
		HealthTimeout:        defaultHealthTimeout,
		DefaultTimeout:       defaultCallTimeout,
	})
}

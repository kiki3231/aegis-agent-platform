package mcp

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/agent-platform/agent-engine/internal/tool/httpsafe"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// HTTPConfig 远程 MCP Server（Streamable HTTP）配置。
// 旧 HTTP+SSE 仅作兼容能力，不作为主方案；本平台远程主路径为 Streamable HTTP。
type HTTPConfig struct {
	Name     string
	Endpoint string
	// HTTPClient 可选；nil 时用 SDK 默认。
	HTTPClient *http.Client
	// MaxRetries 传输层重连次数；0 表示 SDK 默认（5）；负数禁用。
	MaxRetries *int
	// DisableStandaloneSSE 为 true 时仅 request/response（测试/无通知场景常用）。
	DisableStandaloneSSE bool
	HealthTimeout        time.Duration
	DefaultTimeout       time.Duration
}

// defaultHTTPClientFunc 默认使用 SSRF / DNS Rebinding 防护客户端（测试可在 t.Cleanup 中覆盖以访问 httptest）。
var defaultHTTPClientFunc = func(timeout time.Duration) *http.Client {
	return httpsafe.SafeHTTPClient(timeout)
}

// ConnectHTTP 使用官方 SDK StreamableClientTransport 连接远程 MCP Server。
func ConnectHTTP(ctx context.Context, cfg HTTPConfig) (*Session, error) {
	if err := validateSegment("server", cfg.Name); err != nil {
		return nil, err
	}
	if strings.TrimSpace(cfg.Endpoint) == "" {
		return nil, fmt.Errorf("MCP server %q: endpoint 不能为空", cfg.Name)
	}
	httpClient := cfg.HTTPClient
	if httpClient == nil {
		// 默认启用 SSRF / DNS Rebinding 防护客户端
		httpClient = defaultHTTPClientFunc(cfg.DefaultTimeout)
	}
	transport := &mcpsdk.StreamableClientTransport{
		Endpoint:             cfg.Endpoint,
		HTTPClient:           httpClient,
		DisableStandaloneSSE: cfg.DisableStandaloneSSE,
	}
	if cfg.MaxRetries != nil {
		transport.MaxRetries = *cfg.MaxRetries
	}
	client := mcpsdk.NewClient(&mcpsdk.Implementation{
		Name:    "aegis-agent-engine",
		Version: "0.5.0-stage5",
	}, nil)
	cs, err := client.Connect(ctx, transport, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: streamable-http(%s): %v", ErrProtocolIncompatible, cfg.Name, err)
	}
	return newSession(cfg.Name, cs, cfg.HealthTimeout, cfg.DefaultTimeout), nil
}

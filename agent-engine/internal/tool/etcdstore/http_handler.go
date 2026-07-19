package etcdstore

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/agent-platform/agent-engine/internal/tool"
	"github.com/agent-platform/agent-engine/internal/tool/httpsafe"
)

const maxHTTPResp = httpsafe.DefaultMaxRespBytes

// HTTPHandler 远程 HTTP 工具执行器（注册在 etcd 的 type=http 工具）。
// 安全：SSRF + Dial DNS rebinding 防护、响应截断、参数 Schema 基础校验、Idempotency-Key 透传。
func HTTPHandler(def tool.Definition) tool.Handler {
	return func(ctx context.Context, arguments json.RawMessage) (string, error) {
		if def.Endpoint == "" {
			return "", fmt.Errorf("HTTP 工具 %s 未配置 endpoint", def.Name)
		}
		if err := httpsafe.ValidateArgsAgainstSchema(arguments, def.Schema); err != nil {
			return "", fmt.Errorf("参数校验失败: %w", err)
		}
		u, err := httpsafe.ValidateURLHost(ctx, def.Endpoint)
		if err != nil {
			return "", fmt.Errorf("endpoint 不安全: %w", err)
		}
		if err := httpsafe.HostLooksSuspicious(u); err != nil {
			return "", err
		}

		bodyReader := bytes.NewReader(arguments)
		if len(arguments) > httpsafe.DefaultMaxArgBytes {
			return "", fmt.Errorf("请求体过大")
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bodyReader)
		if err != nil {
			return "", err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "agent-platform/1.0")
		if key := tool.IdempotencyKeyFromContext(ctx); key != "" {
			req.Header.Set("Idempotency-Key", key)
		}

		timeout := time.Duration(def.TimeoutMs) * time.Millisecond
		if timeout <= 0 {
			timeout = 10 * time.Second
		}
		client := httpsafe.SafeHTTPClient(timeout)
		resp, err := client.Do(req)
		if err != nil {
			return "", fmt.Errorf("HTTP 工具调用失败: %w", err)
		}
		defer resp.Body.Close()

		body, truncated, err := httpsafe.ReadLimited(resp.Body, maxHTTPResp)
		if err != nil {
			return "", err
		}
		result := map[string]any{
			"status":    resp.StatusCode,
			"body":      string(body),
			"truncated": truncated,
		}
		out, _ := json.Marshal(result)
		return string(out), nil
	}
}

func (w *Watcher) buildHandler(def tool.Definition) tool.Handler {
	switch def.Type {
	case "http":
		return HTTPHandler(def)
	case "builtin", "mcp":
		if h, ok := w.registry.Get(def.Name); ok {
			return h.Handler
		}
		return func(_ context.Context, _ json.RawMessage) (string, error) {
			return "", fmt.Errorf("工具 %s 暂无可用 handler（type=%s）", def.Name, def.Type)
		}
	default:
		return func(_ context.Context, _ json.RawMessage) (string, error) {
			return "", fmt.Errorf("未知工具类型: %s", def.Type)
		}
	}
}

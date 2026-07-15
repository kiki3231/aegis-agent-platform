package etcdstore

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/agent-platform/agent-engine/internal/tool"
)

const maxHTTPResp = 8 * 1024

// HTTPHandler 远程 HTTP 工具执行器（注册在 etcd 的 type=http 工具）
func HTTPHandler(def tool.Definition) tool.Handler {
	return func(ctx context.Context, arguments json.RawMessage) (string, error) {
		if def.Endpoint == "" {
			return "", fmt.Errorf("HTTP 工具 %s 未配置 endpoint", def.Name)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, def.Endpoint, bytes.NewReader(arguments))
		if err != nil {
			return "", err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "agent-platform/1.0")

		timeout := time.Duration(def.TimeoutMs) * time.Millisecond
		if timeout <= 0 {
			timeout = 10 * time.Second
		}
		client := &http.Client{Timeout: timeout}
		resp, err := client.Do(req)
		if err != nil {
			return "", fmt.Errorf("HTTP 工具调用失败: %w", err)
		}
		defer resp.Body.Close()

		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxHTTPResp))
		result := map[string]any{
			"status": resp.StatusCode,
			"body":   string(body),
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
		// builtin 启动时已注册；mcp 在阶段5 实现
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

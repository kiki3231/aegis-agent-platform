package builtin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/agent-platform/agent-engine/internal/tool/httpsafe"
)

// HTTPRequest 内置 HTTP 请求工具。安全约束：
//   - 仅允许 GET / HEAD（只读）
//   - SSRF + Dial 时 DNS rebinding 防护
//   - 响应体截断 8KB
func HTTPRequest(ctx context.Context, arguments json.RawMessage) (string, error) {
	var args struct {
		URL     string            `json:"url"`
		Method  string            `json:"method"`
		Headers map[string]string `json:"headers"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return "", fmt.Errorf("参数解析失败: %w", err)
	}
	method := strings.ToUpper(strings.TrimSpace(args.Method))
	if method == "" {
		method = http.MethodGet
	}
	if method != http.MethodGet && method != http.MethodHead {
		return "", fmt.Errorf("仅允许 GET/HEAD, 收到 %s", method)
	}

	u, err := httpsafe.ValidateURLHost(ctx, args.URL)
	if err != nil {
		return "", err
	}
	if err := httpsafe.HostLooksSuspicious(u); err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(ctx, method, u.String(), nil)
	if err != nil {
		return "", err
	}
	for k, v := range args.Headers {
		if strings.EqualFold(k, "Authorization") || strings.EqualFold(k, "Cookie") {
			continue
		}
		req.Header.Set(k, v)
	}
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", "agent-platform/1.0")
	}

	client := httpsafe.SafeHTTPClient(15 * time.Second)
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("请求失败: %w", err)
	}
	defer resp.Body.Close()

	body, truncated, err := httpsafe.ReadLimited(resp.Body, httpsafe.DefaultMaxRespBytes)
	if err != nil {
		return "", err
	}
	result := map[string]any{
		"status":       resp.StatusCode,
		"content_type": resp.Header.Get("Content-Type"),
		"body":         string(body),
		"truncated":    truncated,
	}
	out, _ := json.Marshal(result)
	return string(out), nil
}

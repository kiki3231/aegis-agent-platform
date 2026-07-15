package builtin

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const maxRespBytes = 8 * 1024 // 响应体截断上限，防止撑爆 LLM 上下文

// HTTPRequest 内置 HTTP 请求工具。安全约束：
//   - 仅允许 GET / HEAD（只读）
//   - 禁止访问私网/环回地址（SSRF 防护）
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

	u, err := url.Parse(args.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return "", fmt.Errorf("非法 URL: %s", args.URL)
	}
	if err := checkSSRF(ctx, u.Hostname()); err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(ctx, method, args.URL, nil)
	if err != nil {
		return "", err
	}
	for k, v := range args.Headers {
		if strings.EqualFold(k, "Authorization") || strings.EqualFold(k, "Cookie") {
			continue // 不透传凭证类头，避免 Agent 被诱导带凭证访问任意地址
		}
		req.Header.Set(k, v)
	}
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", "agent-platform/1.0")
	}

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("请求失败: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxRespBytes))
	result := map[string]any{
		"status":       resp.StatusCode,
		"content_type": resp.Header.Get("Content-Type"),
		"body":         string(body),
		"truncated":    len(body) == maxRespBytes,
	}
	out, _ := json.Marshal(result)
	return string(out), nil
}

// checkSSRF 解析域名并拒绝私网/环回/链路本地地址
func checkSSRF(ctx context.Context, host string) error {
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return fmt.Errorf("域名解析失败: %w", err)
	}
	for _, ip := range ips {
		if ip.IP.IsLoopback() || ip.IP.IsPrivate() || ip.IP.IsLinkLocalUnicast() || ip.IP.IsUnspecified() {
			return fmt.Errorf("禁止访问内网地址 %s", ip.IP)
		}
	}
	return nil
}

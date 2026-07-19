// Package httpsafe 提供远程 HTTP 工具的 SSRF / DNS rebinding / 响应体限制与基础 Schema 校验。
package httpsafe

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

const (
	DefaultMaxRespBytes = 8 * 1024
	DefaultMaxArgBytes  = 64 * 1024
)

// IsBlockedIP 拒绝环回、私网、链路本地、未指定、组播及云元数据网段。
func IsBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	// AWS/GCP/Azure 等链路本地元数据常见地址已由 IsLinkLocalUnicast 覆盖；
	// 额外拒绝 CGNAT 100.64.0.0/10（部分云内网）
	if ip4 := ip.To4(); ip4 != nil {
		if ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
			return true
		}
	}
	return false
}

// ValidateURLHost 解析 host 并拒绝危险字面量 / 解析结果。
func ValidateURLHost(ctx context.Context, rawURL string) (*url.URL, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("非法 URL: %s", rawURL)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("仅允许 http/https，收到 %s", u.Scheme)
	}
	host := u.Hostname()
	if host == "" {
		return nil, fmt.Errorf("非法 URL host: %s", rawURL)
	}
	// 字面量 IP
	if ip := net.ParseIP(host); ip != nil {
		if IsBlockedIP(ip) {
			return nil, fmt.Errorf("禁止访问内网地址 %s", ip)
		}
		if err := HostLooksSuspicious(u); err != nil {
			return nil, err
		}
		return u, nil
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("域名解析失败: %w", err)
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("域名无解析结果: %s", host)
	}
	for _, a := range ips {
		if IsBlockedIP(a.IP) {
			return nil, fmt.Errorf("禁止访问内网地址 %s (%s)", a.IP, host)
		}
	}
	if err := HostLooksSuspicious(u); err != nil {
		return nil, err
	}
	return u, nil
}

// SafeHTTPClient 在 Dial 时再次解析并校验 IP，缓解 DNS rebinding
// （检查时返回公网、连接时切私网）。
func SafeHTTPClient(timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		Proxy: nil, // 禁止走代理绕过 SSRF
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, fmt.Errorf("dial resolve: %w", err)
			}
			var lastErr error
			for _, a := range ips {
				if IsBlockedIP(a.IP) {
					lastErr = fmt.Errorf("禁止访问内网地址 %s (dns-rebind guard)", a.IP)
					continue
				}
				target := net.JoinHostPort(a.IP.String(), port)
				conn, err := dialer.DialContext(ctx, network, target)
				if err == nil {
					return conn, nil
				}
				lastErr = err
			}
			if lastErr == nil {
				lastErr = fmt.Errorf("无可用安全地址: %s", host)
			}
			return nil, lastErr
		},
		ForceAttemptHTTP2:     false,
		MaxIdleConns:          10,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		ResponseHeaderTimeout: timeout,
	}
	return &http.Client{Timeout: timeout, Transport: transport, CheckRedirect: limitRedirects}
}

func limitRedirects(req *http.Request, via []*http.Request) error {
	if len(via) >= 3 {
		return fmt.Errorf("过多重定向")
	}
	// 每次重定向重新校验目标 host（防跳转到内网）
	if _, err := ValidateURLHost(req.Context(), req.URL.String()); err != nil {
		return err
	}
	return nil
}

// ReadLimited 读取响应体，超过 max 则截断。
func ReadLimited(r io.Reader, max int) (body []byte, truncated bool, err error) {
	if max <= 0 {
		max = DefaultMaxRespBytes
	}
	limited := io.LimitReader(r, int64(max)+1)
	body, err = io.ReadAll(limited)
	if err != nil {
		return nil, false, err
	}
	if len(body) > max {
		return body[:max], true, nil
	}
	return body, false, nil
}

// ValidateArgsAgainstSchema 对 LLM 参数做基础 JSON Schema 校验（object/required/type）。
// 非完整 Draft 实现；拒绝明显不合规参数以降低恶意载荷面。
func ValidateArgsAgainstSchema(args json.RawMessage, schema json.RawMessage) error {
	if len(args) > DefaultMaxArgBytes {
		return fmt.Errorf("参数过大: %d > %d", len(args), DefaultMaxArgBytes)
	}
	if len(args) == 0 {
		args = json.RawMessage(`{}`)
	}
	var raw any
	if err := json.Unmarshal(args, &raw); err != nil {
		return fmt.Errorf("参数不是合法 JSON: %w", err)
	}
	obj, ok := raw.(map[string]any)
	if !ok {
		return fmt.Errorf("参数必须是 JSON object")
	}
	if len(schema) == 0 {
		return nil
	}
	var sch map[string]any
	if err := json.Unmarshal(schema, &sch); err != nil {
		return nil // schema 损坏时不阻断（注册时应已校验）；宽松降级
	}
	if t, _ := sch["type"].(string); t != "" && t != "object" {
		return fmt.Errorf("schema.type 仅支持 object，收到 %s", t)
	}
	if req, ok := sch["required"].([]any); ok {
		for _, r := range req {
			name, _ := r.(string)
			if name == "" {
				continue
			}
			if _, exists := obj[name]; !exists {
				return fmt.Errorf("缺少必填字段: %s", name)
			}
		}
	}
	props, _ := sch["properties"].(map[string]any)
	for k, v := range obj {
		if props == nil {
			break
		}
		ps, ok := props[k].(map[string]any)
		if !ok {
			continue
		}
		if err := checkJSONType(v, ps); err != nil {
			return fmt.Errorf("字段 %s: %w", k, err)
		}
	}
	return nil
}

func checkJSONType(v any, propSchema map[string]any) error {
	want, _ := propSchema["type"].(string)
	if want == "" {
		return nil
	}
	switch want {
	case "string":
		if _, ok := v.(string); !ok {
			return fmt.Errorf("期望 string")
		}
	case "number":
		switch v.(type) {
		case float64:
		default:
			return fmt.Errorf("期望 number")
		}
	case "integer":
		f, ok := v.(float64)
		if !ok || f != float64(int64(f)) {
			return fmt.Errorf("期望 integer")
		}
	case "boolean":
		if _, ok := v.(bool); !ok {
			return fmt.Errorf("期望 boolean")
		}
	case "object":
		if _, ok := v.(map[string]any); !ok {
			return fmt.Errorf("期望 object")
		}
	case "array":
		if _, ok := v.([]any); !ok {
			return fmt.Errorf("期望 array")
		}
	case "null":
		if v != nil {
			return fmt.Errorf("期望 null")
		}
	}
	return nil
}

// HostLooksSuspicious 额外启发式：localhost 变体、带用户信息的 URL 等。
func HostLooksSuspicious(u *url.URL) error {
	if u.User != nil {
		return fmt.Errorf("禁止 URL 携带 userinfo")
	}
	h := strings.ToLower(u.Hostname())
	switch h {
	case "localhost", "localhost.localdomain", "metadata", "metadata.google.internal":
		return fmt.Errorf("禁止访问主机 %s", h)
	}
	if strings.HasSuffix(h, ".localhost") || strings.HasSuffix(h, ".local") {
		return fmt.Errorf("禁止访问本地域 %s", h)
	}
	return nil
}

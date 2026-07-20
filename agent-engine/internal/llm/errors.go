package llm

import (
	"errors"
	"fmt"
	"net/http"
)

// HTTPStatusError 表示上游 LLM HTTP 非 2xx 响应。
// Body 已截断，且不得包含 Authorization 头或完整 API Key。
type HTTPStatusError struct {
	StatusCode int
	Body       string
}

func (e *HTTPStatusError) Error() string {
	return fmt.Sprintf("llm status %d: %s", e.StatusCode, e.Body)
}

// IsRetryable 仅对 429 与选定 5xx 允许退避重试；4xx（除 429）与未知错误不重试，避免重试风暴。
func IsRetryable(err error) bool {
	var he *HTTPStatusError
	if !errors.As(err, &he) {
		return false
	}
	switch he.StatusCode {
	case http.StatusTooManyRequests,
		http.StatusBadGateway,
		http.StatusServiceUnavailable,
		http.StatusGatewayTimeout:
		return true
	default:
		return false
	}
}

package tool

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"
)

// Auditor 工具调用审计接口。阶段2 用日志实现，阶段4 落 PG audit_logs 表。
type Auditor interface {
	Record(ctx context.Context, entry AuditEntry)
}

type AuditEntry struct {
	SessionID    string
	ToolName     string
	Input        json.RawMessage
	OutputDigest string // 输出 SHA256 摘要 + 前缀预览
	Status       string // success / failed / denied / timeout
	DurationMs   int64
}

// LogAuditor 仅打日志的审计实现
type LogAuditor struct{}

func (LogAuditor) Record(_ context.Context, e AuditEntry) {
	slog.Info("tool_audit",
		"session", e.SessionID, "tool", e.ToolName,
		"status", e.Status, "duration_ms", e.DurationMs, "digest", e.OutputDigest)
}

// Executor 工具执行器：统一超时、重试、审计。
type Executor struct {
	auditor        Auditor
	defaultTimeout time.Duration
	maxRetries     int
}

func NewExecutor(auditor Auditor, defaultTimeout time.Duration) *Executor {
	if auditor == nil {
		auditor = LogAuditor{}
	}
	return &Executor{auditor: auditor, defaultTimeout: defaultTimeout, maxRetries: 2}
}

// Result 工具执行结果。Err 非空时 Output 携带回给 LLM 的错误 observation
// （Agent 系统的关键设计：失败不终止，交给 LLM 自行调整策略）。
type Result struct {
	Output     string
	Err        error
	DurationMs int64
}

// Execute 执行一次工具调用。
// 重试策略：仅只读或声明幂等键的工具自动重试（指数退避），其余失败直接回报。
func (e *Executor) Execute(ctx context.Context, sessionID string, t *Tool, arguments json.RawMessage) Result {
	timeout := e.defaultTimeout
	if t.Def.TimeoutMs > 0 {
		timeout = time.Duration(t.Def.TimeoutMs) * time.Millisecond
	}

	retriable := t.Def.ReadOnly || t.Def.IdempotencyKey != ""
	attempts := 1
	if retriable {
		attempts = e.maxRetries + 1
	}

	start := time.Now()
	var out string
	var err error
	for i := 0; i < attempts; i++ {
		if i > 0 {
			backoff := time.Duration(1<<uint(i-1)) * 500 * time.Millisecond
			select {
			case <-ctx.Done():
				err = ctx.Err()
				i = attempts // 退出
				continue
			case <-time.After(backoff):
			}
		}
		out, err = e.executeOnce(ctx, t, arguments, timeout)
		if err == nil {
			break
		}
		// 父 ctx 已取消则不再重试
		if ctx.Err() != nil {
			break
		}
	}
	duration := time.Since(start).Milliseconds()

	status := "success"
	if err != nil {
		status = "failed"
		if ctx.Err() == context.DeadlineExceeded || err == context.DeadlineExceeded {
			status = "timeout"
		}
	}
	e.auditor.Record(ctx, AuditEntry{
		SessionID:    sessionID,
		ToolName:     t.Def.Name,
		Input:        arguments,
		OutputDigest: digest(out, err),
		Status:       status,
		DurationMs:   duration,
	})

	if err != nil {
		// 错误信息作为 observation 回给 LLM
		return Result{
			Output:     fmt.Sprintf(`{"error":%q,"hint":"工具执行失败，请调整参数重试或改用其他方式"}`, err.Error()),
			Err:        err,
			DurationMs: duration,
		}
	}
	return Result{Output: out, DurationMs: duration}
}

func (e *Executor) executeOnce(ctx context.Context, t *Tool, arguments json.RawMessage, timeout time.Duration) (string, error) {
	// 单工具独立超时，级联继承父 ctx（Agent 全局超时/用户取消）
	toolCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	done := make(chan struct{})
	var out string
	var err error
	go func() {
		defer close(done)
		defer func() {
			if r := recover(); r != nil {
				err = fmt.Errorf("工具 panic: %v", r)
			}
		}()
		out, err = t.Handler(toolCtx, arguments)
	}()

	select {
	case <-toolCtx.Done():
		return "", fmt.Errorf("工具 %s 超时(%s): %w", t.Def.Name, timeout, toolCtx.Err())
	case <-done:
		return out, err
	}
}

func digest(out string, err error) string {
	if err != nil {
		return "error: " + truncateStr(err.Error(), 128)
	}
	h := sha256.Sum256([]byte(out))
	return hex.EncodeToString(h[:8]) + " " + truncateStr(out, 100)
}

func truncateStr(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "..."
}

package tool

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/agent-platform/agent-engine/internal/toolinv"
)

// Auditor 工具调用审计接口（日志旁路；权威审计在 toolinv Store）。
type Auditor interface {
	Record(ctx context.Context, entry AuditEntry)
}

type AuditEntry struct {
	SessionID      string
	RunID          string
	CallID         string
	ToolName       string
	Input          json.RawMessage
	OutputDigest   string
	Status         string // success / failed / denied / timeout / unknown / idempotent_hit
	DurationMs     int64
	IdempotencyKey string
}

// LogAuditor 仅打日志的审计实现
type LogAuditor struct{}

func (LogAuditor) Record(_ context.Context, e AuditEntry) {
	slog.Info("tool_audit",
		"session", e.SessionID, "run_id", e.RunID, "call_id", e.CallID,
		"tool", e.ToolName, "status", e.Status, "duration_ms", e.DurationMs,
		"digest", e.OutputDigest, "idempotency_key", e.IdempotencyKey)
}

// CallMeta 单次工具调用元数据（阶段 3）。
type CallMeta struct {
	SessionID string
	RunID     string
	CallID    string
}

// Executor 工具执行器：统一超时、受控重试、审计与幂等状态机。
type Executor struct {
	auditor        Auditor
	defaultTimeout time.Duration
	maxRetries     int
	tracker        *toolinv.Tracker
}

func NewExecutor(auditor Auditor, defaultTimeout time.Duration) *Executor {
	if auditor == nil {
		auditor = LogAuditor{}
	}
	return &Executor{auditor: auditor, defaultTimeout: defaultTimeout, maxRetries: 2}
}

// SetTracker 注入工具调用 Tracker（审计落库 + 去重）。nil 时仅日志审计。
func (e *Executor) SetTracker(t *toolinv.Tracker) {
	e.tracker = t
}

// Result 工具执行结果。Err 非空时 Output 携带回给 LLM 的错误 observation。
type Result struct {
	Output     string
	Err        error
	DurationMs int64
	Status     toolinv.Status // 空表示未走状态机
}

// Execute 执行一次工具调用（兼容旧签名：无 run/call 元数据）。
func (e *Executor) Execute(ctx context.Context, sessionID string, t *Tool, arguments json.RawMessage) Result {
	return e.ExecuteCall(ctx, CallMeta{SessionID: sessionID}, t, arguments)
}

// ExecuteCall 带 run/call 元数据的执行入口。
// 重试策略：
//   - 只读工具：明确 FAILED 可受控重试；UNKNOWN 不出现（超时亦标 FAILED）。
//   - 副作用工具：必须经 Tracker；超时/不确定 → UNKNOWN，禁止自动重试。
//   - Redis 去重不可用且为副作用 → fail-closed。
func (e *Executor) ExecuteCall(ctx context.Context, meta CallMeta, t *Tool, arguments json.RawMessage) Result {
	timeout := e.defaultTimeout
	if t.Def.TimeoutMs > 0 {
		timeout = time.Duration(t.Def.TimeoutMs) * time.Millisecond
	}
	sideEffect := !t.Def.ReadOnly
	start := time.Now()

	var (
		invKey string
		inv    *toolinv.Invocation
	)

	if e.tracker != nil && meta.RunID != "" {
		begin, err := e.tracker.Begin(ctx, toolinv.BeginParams{
			RunID: meta.RunID, SessionID: meta.SessionID,
			ToolName: t.Def.Name, CallID: meta.CallID, Arguments: arguments,
			ToolKeyTpl: t.Def.IdempotencyKey, SideEffect: sideEffect,
		})
		if err != nil {
			duration := time.Since(start).Milliseconds()
			status := "failed"
			out := fmt.Sprintf(`{"error":%q,"hint":"工具调用被拒绝"}`, err.Error())
			if errors.Is(err, toolinv.ErrUnknownNoRetry) {
				status = "unknown"
				out = fmt.Sprintf(`{"error":%q,"hint":"上次结果 UNKNOWN，禁止盲目重试，请人工对账"}`, err.Error())
			} else if errors.Is(err, toolinv.ErrDedupUnavailable) {
				status = "denied"
				out = fmt.Sprintf(`{"error":%q,"hint":"幂等去重不可用（fail-closed），拒绝执行副作用工具"}`, err.Error())
			} else if errors.Is(err, toolinv.ErrInFlight) {
				status = "denied"
			}
			final := toolinv.Failed
			if errors.Is(err, toolinv.ErrUnknownNoRetry) {
				final = toolinv.Unknown
			}
			e.auditor.Record(ctx, AuditEntry{
				SessionID: meta.SessionID, RunID: meta.RunID, CallID: meta.CallID,
				ToolName: t.Def.Name, Input: arguments, OutputDigest: digest(out, err),
				Status: status, DurationMs: duration,
			})
			return Result{Output: out, Err: err, DurationMs: duration, Status: final}
		}
		if begin.Cached {
			duration := time.Since(start).Milliseconds()
			e.auditor.Record(ctx, AuditEntry{
				SessionID: meta.SessionID, RunID: meta.RunID, CallID: meta.CallID,
				ToolName: t.Def.Name, Input: arguments, OutputDigest: digest(begin.CachedOutput, nil),
				Status: "idempotent_hit", DurationMs: duration, IdempotencyKey: begin.IdempotencyKey,
			})
			return Result{Output: begin.CachedOutput, DurationMs: duration, Status: toolinv.Succeeded}
		}
		inv = begin.Invocation
		invKey = begin.IdempotencyKey
	}

	ctx = WithIdempotencyKey(ctx, invKey)

	// 无 Tracker 时的旧重试：只读或声明了模板的工具
	retriable := t.Def.ReadOnly || t.Def.IdempotencyKey != ""
	if e.tracker != nil && meta.RunID != "" {
		// 有 Tracker：副作用不在 Execute 内循环重试（防 UNKNOWN 窗口放大）；只读可重试
		retriable = t.Def.ReadOnly
	}
	attempts := 1
	if retriable {
		attempts = e.maxRetries + 1
	}

	var out string
	var err error
	var finalStatus toolinv.Status
	for i := 0; i < attempts; i++ {
		if i > 0 {
			backoff := time.Duration(1<<uint(i-1)) * 500 * time.Millisecond
			timer := time.NewTimer(backoff)
			select {
			case <-ctx.Done():
				timer.Stop()
				err = ctx.Err()
				i = attempts
				continue
			case <-timer.C:
			}
		}
		out, err = e.executeOnce(ctx, t, arguments, timeout)
		if err == nil {
			finalStatus = toolinv.Succeeded
			break
		}
		finalStatus = toolinv.ClassifyOutcome(err, sideEffect)
		if finalStatus == toolinv.Unknown {
			// UNKNOWN 禁止继续重试
			break
		}
		if ctx.Err() != nil {
			break
		}
		if !retriable {
			break
		}
		// 明确 FAILED 才进入下一轮
		if !toolinv.AllowsAutoRetry(finalStatus) {
			break
		}
	}
	duration := time.Since(start).Milliseconds()

	if inv != nil && e.tracker != nil {
		to := finalStatus
		if to == "" {
			to = toolinv.ClassifyOutcome(err, sideEffect)
		}
		completeCtx, completeCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		cerr := e.tracker.Complete(completeCtx, inv, to, out, err)
		completeCancel()
		if cerr != nil {
			slog.Warn("toolinv_complete", "err", cerr, "invocation", inv.ID)
			err = errors.Join(err, fmt.Errorf("工具调用审计落库失败: %w", cerr))
			finalStatus = toolinv.Failed
			if sideEffect {
				finalStatus = toolinv.Unknown
			}
		}
	}

	auditStatus := "success"
	if err != nil {
		auditStatus = "failed"
		if finalStatus == toolinv.Unknown {
			auditStatus = "unknown"
		} else if ctx.Err() == context.DeadlineExceeded || errors.Is(err, context.DeadlineExceeded) {
			auditStatus = "timeout"
		}
	}
	e.auditor.Record(ctx, AuditEntry{
		SessionID: meta.SessionID, RunID: meta.RunID, CallID: meta.CallID,
		ToolName: t.Def.Name, Input: arguments, OutputDigest: digest(out, err),
		Status: auditStatus, DurationMs: duration, IdempotencyKey: invKey,
	})

	if err != nil {
		hint := "工具执行失败，请调整参数重试或改用其他方式"
		if finalStatus == toolinv.Unknown {
			hint = "结果不确定(UNKNOWN)，禁止盲目重试，请人工对账后再继续"
		}
		return Result{
			Output:     fmt.Sprintf(`{"error":%q,"hint":%q,"status":%q}`, err.Error(), hint, finalStatus),
			Err:        err,
			DurationMs: duration,
			Status:     finalStatus,
		}
	}
	return Result{Output: out, DurationMs: duration, Status: toolinv.Succeeded}
}

func (e *Executor) executeOnce(ctx context.Context, t *Tool, arguments json.RawMessage, timeout time.Duration) (string, error) {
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

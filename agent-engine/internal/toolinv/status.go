package toolinv

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// Status 工具调用状态（与 tool_invocations.status 对齐）。
type Status string

const (
	Prepared  Status = "PREPARED"
	Running   Status = "RUNNING"
	Succeeded Status = "SUCCEEDED"
	Failed    Status = "FAILED"
	Unknown   Status = "UNKNOWN" // 副作用结果不确定；禁止盲目自动重试
)

// Terminal 终态：不可再自动推进（UNKNOWN 需人工对账）。
func Terminal(s Status) bool {
	switch s {
	case Succeeded, Failed, Unknown:
		return true
	default:
		return false
	}
}

// AllowsAutoRetry 仅明确 FAILED 允许受控自动重试；UNKNOWN 禁止。
func AllowsAutoRetry(s Status) bool {
	return s == Failed
}

var allowed = map[Status]map[Status]struct{}{
	Prepared: {
		Running: {},
		Failed:  {}, // 准备后拒绝执行（去重不可用 / 校验失败等）
	},
	Running: {
		Succeeded: {},
		Failed:    {},
		Unknown:   {},
	},
	Succeeded: {},
	Failed:    {},
	Unknown:   {},
}

// CanTransition 判断 from -> to 是否合法。
func CanTransition(from, to Status) bool {
	if from == to {
		return false
	}
	next, ok := allowed[from]
	if !ok {
		return false
	}
	_, ok = next[to]
	return ok
}

// ValidateTransition 校验状态边；非法时返回错误。
func ValidateTransition(from, to Status) error {
	if !CanTransition(from, to) {
		return fmt.Errorf("illegal tool invocation transition: %s -> %s", from, to)
	}
	return nil
}

// ClassifyOutcome 根据执行错误与是否副作用工具判定终态。
// 副作用工具在超时/上下文取消时标 UNKNOWN（不确定是否已产生副作用）；
// 只读工具超时标 FAILED（可安全重试）。
func ClassifyOutcome(err error, sideEffect bool) Status {
	if err == nil {
		return Succeeded
	}
	if sideEffect && isIndeterminate(err) {
		return Unknown
	}
	return Failed
}

func isIndeterminate(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "超时") ||
		strings.Contains(msg, "timeout") ||
		strings.Contains(msg, "deadline exceeded") ||
		strings.Contains(msg, "canceled") ||
		strings.Contains(msg, "cancelled")
}

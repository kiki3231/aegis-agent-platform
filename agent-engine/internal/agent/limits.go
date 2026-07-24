package agent

import (
	"context"
	"time"

	"github.com/agent-platform/agent-engine/internal/planner"
)

// Limits Supervisor 运行时硬限制骨架（总 token / 总超时 / 最大并发 Worker）。
// 单 Agent 场景可不创建；Worker 嵌套委派时复用同一 Limits，但不再注入 delegate 工具。
type Limits struct {
	TokenBudget          *planner.TokenBudget
	MaxConcurrentWorkers int
	workerSem            chan struct{}
}

// NewLimits 构造共享限制。tokenLimit<=0 表示不设硬上限（仍跟踪用量）；
// maxWorkers<=0 时默认 3。
func NewLimits(tokenLimit, maxWorkers int) *Limits {
	if maxWorkers <= 0 {
		maxWorkers = 3
	}
	return &Limits{
		TokenBudget:          &planner.TokenBudget{Limit: tokenLimit},
		MaxConcurrentWorkers: maxWorkers,
		workerSem:            make(chan struct{}, maxWorkers),
	}
}

// AcquireWorker 占用一个并发 Worker 槽位；ctx 取消时返回错误，避免泄漏等待。
func (l *Limits) AcquireWorker(ctx context.Context) error {
	if l == nil || l.workerSem == nil {
		return nil
	}
	select {
	case l.workerSem <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// ReleaseWorker 释放并发槽位。
func (l *Limits) ReleaseWorker() {
	if l == nil || l.workerSem == nil {
		return
	}
	select {
	case <-l.workerSem:
	default:
	}
}

// ActiveWorkers 当前占用的并发槽位数（测试用）。
func (l *Limits) ActiveWorkers() int {
	if l == nil || l.workerSem == nil {
		return 0
	}
	return len(l.workerSem)
}

// withDeadline 在父 ctx 上叠加超时；若父 ctx 已有更早 deadline 则取较早者。
func withDeadline(parent context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if d <= 0 {
		return context.WithCancel(parent)
	}
	return context.WithTimeout(parent, d)
}

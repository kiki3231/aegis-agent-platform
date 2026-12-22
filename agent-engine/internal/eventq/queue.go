package eventq

import (
	"context"
	"errors"
	"sync/atomic"

	"github.com/agent-platform/agent-engine/internal/planner"
)

// ErrSlowConsumer 队列已满且策略为 FailFast（或不可丢弃的关键事件）。
var ErrSlowConsumer = errors.New("event queue full: slow consumer")

// ErrDropped 非关键事件（如 token）在 DropTokens 策略下被丢弃。
var ErrDropped = errors.New("event dropped")

// Policy 慢消费者策略。
type Policy string

const (
	// PolicyDropTokens 队列满时丢弃 TOKEN，保留 thought/tool/done/error；仍满则 FailFast。
	PolicyDropTokens Policy = "drop_tokens"
	// PolicyFailFast 队列满立即返回 ErrSlowConsumer，不阻塞、不另起 goroutine。
	PolicyFailFast Policy = "fail_fast"
)

// Queue 有界事件队列：生产者非阻塞（或按策略丢弃），避免背压时堆积 goroutine。
type Queue struct {
	ch       chan planner.Event
	policy   Policy
	dropped  atomic.Int64
	rejected atomic.Int64
}

func New(size int, policy Policy) *Queue {
	if size < 1 {
		size = 64
	}
	if policy == "" {
		policy = PolicyDropTokens
	}
	return &Queue{ch: make(chan planner.Event, size), policy: policy}
}

func (q *Queue) C() <-chan planner.Event { return q.ch }

func (q *Queue) Close() { close(q.ch) }

func (q *Queue) Dropped() int64  { return q.dropped.Load() }
func (q *Queue) Rejected() int64 { return q.rejected.Load() }

// TrySend 非阻塞入队。ctx 取消时返回 ctx.Err()。
func (q *Queue) TrySend(ctx context.Context, e planner.Event) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
	}
	select {
	case q.ch <- e:
		return nil
	default:
		return q.onFull(ctx, e)
	}
}

// SendBlocking 阻塞入队（用于 DONE / ERROR 等不可丢弃的终态事件）。
func (q *Queue) SendBlocking(ctx context.Context, e planner.Event) error {
	select {
	case q.ch <- e:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (q *Queue) onFull(ctx context.Context, e planner.Event) error {
	if q.policy == PolicyDropTokens && e.Type == planner.EventToken {
		q.dropped.Add(1)
		return ErrDropped
	}
	// 再尝试一次（可能消费者刚腾出空位）；仍满则 fail-fast
	select {
	case q.ch <- e:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	default:
		q.rejected.Add(1)
		return ErrSlowConsumer
	}
}

// Emitter 将有界队列适配为 planner.Emitter。
// TOKEN 丢弃对调用方视为成功（不中断 ReAct）；SlowConsumer 向上返回错误。
func (q *Queue) Emitter() planner.Emitter {
	return planner.EmitterFunc(func(ctx context.Context, e planner.Event) error {
		err := q.TrySend(ctx, e)
		if errors.Is(err, ErrDropped) {
			return nil
		}
		return err
	})
}

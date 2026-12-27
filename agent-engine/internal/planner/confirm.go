package planner

import (
	"context"
	"sync"
	"time"
)

type confirmationKey struct {
	sessionID string
	callID    string
}

type ConfirmHub struct {
	mu      sync.Mutex
	pending map[confirmationKey]chan ConfirmDecision
}

type ConfirmDecision struct {
	Approved bool
	Reason   string
}

func NewConfirmHub() *ConfirmHub {
	return &ConfirmHub{pending: make(map[confirmationKey]chan ConfirmDecision)}
}

func (h *ConfirmHub) Wait(ctx context.Context, sessionID, callID string, timeout time.Duration) ConfirmDecision {
	decision, _ := h.request(ctx, sessionID, callID, timeout, func() error { return nil })
	return decision
}

func (h *ConfirmHub) request(ctx context.Context, sessionID, callID string, timeout time.Duration, publish func() error) (ConfirmDecision, error) {
	key := confirmationKey{sessionID: sessionID, callID: callID}
	ch := make(chan ConfirmDecision, 1)
	h.mu.Lock()
	h.pending[key] = ch
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		if h.pending[key] == ch {
			delete(h.pending, key)
		}
		h.mu.Unlock()
	}()
	if err := publish(); err != nil {
		return ConfirmDecision{}, err
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case decision := <-ch:
		return decision, nil
	case <-timer.C:
		return ConfirmDecision{Approved: false, Reason: "确认等待超时，已自动拒绝"}, nil
	case <-ctx.Done():
		return ConfirmDecision{Approved: false, Reason: "会话已取消"}, nil
	}
}

func (h *ConfirmHub) Resolve(sessionID, callID string, decision ConfirmDecision) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	ch, ok := h.pending[confirmationKey{sessionID: sessionID, callID: callID}]
	if !ok {
		return false
	}
	select {
	case ch <- decision:
		return true
	default:
		return false
	}
}

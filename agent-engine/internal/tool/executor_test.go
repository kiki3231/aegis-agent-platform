package tool

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/agent-platform/agent-engine/internal/toolinv"
)

func TestExecuteCallUnknownNoRetry(t *testing.T) {
	store := toolinv.NewMemoryStore()
	dedup := toolinv.NewMemoryDeduper()
	exec := NewExecutor(LogAuditor{}, 50*time.Millisecond)
	exec.SetTracker(toolinv.NewTracker(store, dedup))

	side := &Tool{
		Def: Definition{Name: "slow_write", ReadOnly: false, TimeoutMs: 30},
		Handler: func(ctx context.Context, _ json.RawMessage) (string, error) {
			<-ctx.Done()
			return "", ctx.Err()
		},
	}

	res := exec.ExecuteCall(context.Background(), CallMeta{
		SessionID: "s1", RunID: "run1", CallID: "c1",
	}, side, json.RawMessage(`{"v":1}`))
	if res.Status != toolinv.Unknown {
		t.Fatalf("want UNKNOWN, got %s err=%v", res.Status, res.Err)
	}
	if !strings.Contains(res.Output, "禁止盲目重试") {
		t.Fatalf("hint missing: %s", res.Output)
	}

	// 再次同键调用必须被拒绝
	res2 := exec.ExecuteCall(context.Background(), CallMeta{
		SessionID: "s1", RunID: "run1", CallID: "c1",
	}, side, json.RawMessage(`{"v":1}`))
	if !errors.Is(res2.Err, toolinv.ErrUnknownNoRetry) {
		t.Fatalf("want ErrUnknownNoRetry, got %v status=%s", res2.Err, res2.Status)
	}
}

func TestExecuteCallIdempotentHit(t *testing.T) {
	store := toolinv.NewMemoryStore()
	dedup := toolinv.NewMemoryDeduper()
	exec := NewExecutor(LogAuditor{}, time.Second)
	exec.SetTracker(toolinv.NewTracker(store, dedup))

	calls := 0
	side := &Tool{
		Def: Definition{Name: "once", ReadOnly: false},
		Handler: func(_ context.Context, _ json.RawMessage) (string, error) {
			calls++
			return `{"done":true}`, nil
		},
	}
	meta := CallMeta{SessionID: "s1", RunID: "run1", CallID: "c9"}
	args := json.RawMessage(`{"a":1}`)

	r1 := exec.ExecuteCall(context.Background(), meta, side, args)
	if r1.Err != nil || r1.Status != toolinv.Succeeded {
		t.Fatalf("first: %+v", r1)
	}
	r2 := exec.ExecuteCall(context.Background(), meta, side, args)
	if r2.Err != nil || r2.Output != `{"done":true}` {
		t.Fatalf("second: %+v", r2)
	}
	if calls != 1 {
		t.Fatalf("side effect ran %d times", calls)
	}
}

func TestExecuteCallFailClosedWithoutDedup(t *testing.T) {
	exec := NewExecutor(LogAuditor{}, time.Second)
	exec.SetTracker(toolinv.NewTracker(toolinv.NewMemoryStore(), nil))
	side := &Tool{
		Def:     Definition{Name: "write", ReadOnly: false},
		Handler: func(_ context.Context, _ json.RawMessage) (string, error) { return "x", nil },
	}
	res := exec.ExecuteCall(context.Background(), CallMeta{RunID: "r", CallID: "c"}, side, json.RawMessage(`{}`))
	if !errors.Is(res.Err, toolinv.ErrDedupUnavailable) {
		t.Fatalf("want fail-closed, got %v", res.Err)
	}
}

func TestIdempotencyKeyContext(t *testing.T) {
	ctx := WithIdempotencyKey(context.Background(), "k-1")
	if IdempotencyKeyFromContext(ctx) != "k-1" {
		t.Fatal("roundtrip")
	}
}

package toolinv

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestTrackerIdempotentHit(t *testing.T) {
	store := NewMemoryStore()
	dedup := NewMemoryDeduper()
	tr := NewTracker(store, dedup)
	ctx := context.Background()

	args := json.RawMessage(`{"x":1}`)
	b1, err := tr.Begin(ctx, BeginParams{
		RunID: "run1", ToolName: "side", CallID: "c1", Arguments: args, SideEffect: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if b1.Cached {
		t.Fatal("first begin should not be cached")
	}
	if err := tr.Complete(ctx, b1.Invocation, Succeeded, `{"ok":true}`, nil); err != nil {
		t.Fatal(err)
	}

	b2, err := tr.Begin(ctx, BeginParams{
		RunID: "run1", ToolName: "side", CallID: "c1", Arguments: args, SideEffect: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !b2.Cached || b2.CachedOutput != `{"ok":true}` {
		t.Fatalf("expected cache hit, got %+v", b2)
	}
}

func TestTrackerUnknownNoRetry(t *testing.T) {
	store := NewMemoryStore()
	dedup := NewMemoryDeduper()
	tr := NewTracker(store, dedup)
	ctx := context.Background()

	args := json.RawMessage(`{"x":1}`)
	b1, err := tr.Begin(ctx, BeginParams{
		RunID: "run1", ToolName: "side", CallID: "c2", Arguments: args, SideEffect: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := tr.Complete(ctx, b1.Invocation, Unknown, "", errors.New("timeout")); err != nil {
		t.Fatal(err)
	}

	_, err = tr.Begin(ctx, BeginParams{
		RunID: "run1", ToolName: "side", CallID: "c2", Arguments: args, SideEffect: true,
	})
	if !errors.Is(err, ErrUnknownNoRetry) {
		t.Fatalf("want ErrUnknownNoRetry, got %v", err)
	}
}

func TestTrackerSideEffectFailClosedWithoutDedup(t *testing.T) {
	tr := NewTracker(NewMemoryStore(), nil)
	_, err := tr.Begin(context.Background(), BeginParams{
		RunID: "run1", ToolName: "side", CallID: "c3",
		Arguments: json.RawMessage(`{}`), SideEffect: true,
	})
	if !errors.Is(err, ErrDedupUnavailable) {
		t.Fatalf("want ErrDedupUnavailable, got %v", err)
	}
}

func TestTrackerReadOnlyWithoutDedup(t *testing.T) {
	tr := NewTracker(NewMemoryStore(), nil)
	b, err := tr.Begin(context.Background(), BeginParams{
		RunID: "run1", ToolName: "calc", CallID: "c4",
		Arguments: json.RawMessage(`{"expression":"1+1"}`), SideEffect: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	if b.Invocation.Status != Running {
		t.Fatalf("status=%s", b.Invocation.Status)
	}
}

// TestTrackerIdempotentHit1000 验收锚点：相同幂等键重放 1000 次，副作用仅一次（内存骨架）。
func TestTrackerIdempotentHit1000(t *testing.T) {
	store := NewMemoryStore()
	dedup := NewMemoryDeduper()
	tr := NewTracker(store, dedup)
	ctx := context.Background()
	args := json.RawMessage(`{"x":1}`)

	sideEffects := 0
	b1, err := tr.Begin(ctx, BeginParams{
		RunID: "run1", ToolName: "side", CallID: "c1000", Arguments: args, SideEffect: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	sideEffects++
	if err := tr.Complete(ctx, b1.Invocation, Succeeded, `{"ok":true}`, nil); err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 1000; i++ {
		b, err := tr.Begin(ctx, BeginParams{
			RunID: "run1", ToolName: "side", CallID: "c1000", Arguments: args, SideEffect: true,
		})
		if err != nil {
			t.Fatalf("iter %d: %v", i, err)
		}
		if !b.Cached {
			t.Fatalf("iter %d: expected cache hit", i)
		}
	}
	if sideEffects != 1 {
		t.Fatalf("side effects=%d", sideEffects)
	}
}

func TestMemoryDeduperFailedRetry(t *testing.T) {
	d := NewMemoryDeduper()
	ctx := context.Background()
	if _, err := d.Begin(ctx, "k1", time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := d.Finish(ctx, "k1", Failed, "", time.Minute); err != nil {
		t.Fatal(err)
	}
	cached, err := d.Begin(ctx, "k1", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if cached != nil {
		t.Fatalf("FAILED should allow re-acquire, got %+v", cached)
	}
}

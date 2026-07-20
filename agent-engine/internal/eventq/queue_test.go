package eventq

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/agent-platform/agent-engine/internal/planner"
)

func TestDropTokensWhenFull(t *testing.T) {
	q := New(1, PolicyDropTokens)
	if err := q.TrySend(context.Background(), planner.Event{Type: planner.EventThought}); err != nil {
		t.Fatal(err)
	}
	err := q.TrySend(context.Background(), planner.Event{Type: planner.EventToken})
	if !errors.Is(err, ErrDropped) {
		t.Fatalf("want ErrDropped, got %v", err)
	}
	if q.Dropped() != 1 {
		t.Fatalf("dropped=%d", q.Dropped())
	}
}

func TestFailFastWhenFull(t *testing.T) {
	q := New(1, PolicyFailFast)
	_ = q.TrySend(context.Background(), planner.Event{Type: planner.EventThought})
	start := time.Now()
	err := q.TrySend(context.Background(), planner.Event{Type: planner.EventThought})
	if !errors.Is(err, ErrSlowConsumer) {
		t.Fatalf("want ErrSlowConsumer, got %v", err)
	}
	if time.Since(start) > 50*time.Millisecond {
		t.Fatal("must not block on full queue")
	}
}

func TestCriticalEventFailFastEvenWithDropPolicy(t *testing.T) {
	q := New(1, PolicyDropTokens)
	_ = q.TrySend(context.Background(), planner.Event{Type: planner.EventThought})
	err := q.TrySend(context.Background(), planner.Event{Type: planner.EventDone})
	if !errors.Is(err, ErrSlowConsumer) {
		t.Fatalf("done must not be dropped silently; got %v", err)
	}
}

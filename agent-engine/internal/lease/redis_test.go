package lease

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func TestRedisAcquireRenewRelease(t *testing.T) {
	mr := miniredis.RunT(t)
	m := NewRedisManagerFromClient(redis.NewClient(&redis.Options{Addr: mr.Addr()}))
	ctx := context.Background()

	h, err := m.Acquire(ctx, "run-1", "owner-a", 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if h.Token < 1 {
		t.Fatalf("token=%d", h.Token)
	}
	if err := m.Assert(ctx, h); err != nil {
		t.Fatal(err)
	}
	if err := m.Renew(ctx, h); err != nil {
		t.Fatal(err)
	}
	if err := m.Release(ctx, h); err != nil {
		t.Fatal(err)
	}
	if err := m.Assert(ctx, h); !errors.Is(err, ErrFenced) {
		t.Fatalf("want ErrFenced after release, got %v", err)
	}
}

func TestRedisFencingBlocksStaleOwner(t *testing.T) {
	mr := miniredis.RunT(t)
	m := NewRedisManagerFromClient(redis.NewClient(&redis.Options{Addr: mr.Addr()}))
	ctx := context.Background()

	old, err := m.Acquire(ctx, "run-1", "owner-old", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	mr.FastForward(2 * time.Second)

	neu, err := m.Acquire(ctx, "run-1", "owner-new", 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if neu.Token <= old.Token {
		t.Fatalf("fencing token must increase: old=%d new=%d", old.Token, neu.Token)
	}
	if err := m.Assert(ctx, old); !errors.Is(err, ErrFenced) {
		t.Fatalf("stale owner should be fenced, got %v", err)
	}
	if err := m.Renew(ctx, old); !errors.Is(err, ErrFenced) {
		t.Fatalf("stale renew should be fenced, got %v", err)
	}
	if err := m.Assert(ctx, neu); err != nil {
		t.Fatal(err)
	}
}

func TestRedisAcquireConflict(t *testing.T) {
	mr := miniredis.RunT(t)
	m := NewRedisManagerFromClient(redis.NewClient(&redis.Options{Addr: mr.Addr()}))
	ctx := context.Background()

	if _, err := m.Acquire(ctx, "run-1", "a", 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Acquire(ctx, "run-1", "b", 5*time.Second); !errors.Is(err, ErrNotAcquired) {
		t.Fatalf("want ErrNotAcquired, got %v", err)
	}
}

func TestRedisUnavailableFailClosed(t *testing.T) {
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	m := NewRedisManagerFromClient(client)
	mr.Close()
	ctx := context.Background()

	if err := m.Ping(ctx); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("want ErrUnavailable, got %v", err)
	}
	if _, err := m.Acquire(ctx, "run-1", "a", time.Second); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("want ErrUnavailable on acquire, got %v", err)
	}
}

func TestMemoryFencing(t *testing.T) {
	m := NewMemoryManager()
	ctx := context.Background()
	old, err := m.Acquire(ctx, "r", "a", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	m.ExpireForTest("r")
	neu, err := m.Acquire(ctx, "r", "b", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Assert(ctx, old); !errors.Is(err, ErrFenced) {
		t.Fatalf("got %v", err)
	}
	if neu.Token <= old.Token {
		t.Fatalf("token not increased")
	}
}

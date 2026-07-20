package ratelimit

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func TestMemoryFourLevels(t *testing.T) {
	lim := NewMemoryLimiter(Config{Global: 10, User: 2, Agent: 5, Model: 5, Window: time.Minute})
	key := Key{User: "u1", Agent: "a1", Model: "m1"}
	if err := lim.Allow(context.Background(), key); err != nil {
		t.Fatal(err)
	}
	if err := lim.Allow(context.Background(), key); err != nil {
		t.Fatal(err)
	}
	err := lim.Allow(context.Background(), key)
	if !errors.Is(err, ErrLimited) {
		t.Fatalf("want ErrLimited, got %v", err)
	}
}

func TestMemoryFailFastDoesNotSpin(t *testing.T) {
	lim := NewMemoryLimiter(Config{Global: 1, User: 100, Agent: 100, Model: 100, Window: time.Minute})
	key := Key{User: "u", Agent: "a", Model: "m"}
	_ = lim.Allow(context.Background(), key)
	start := time.Now()
	for i := 0; i < 100; i++ {
		_ = lim.Allow(context.Background(), key)
	}
	if time.Since(start) > 200*time.Millisecond {
		t.Fatal("rate limit must fail fast without spinning")
	}
}

func TestRedisLimiter(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer mr.Close()
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	lim := NewRedisLimiterFromClient(client, Config{Global: 2, User: 10, Agent: 10, Model: 10, Window: time.Minute})
	key := Key{User: "u", Agent: "a", Model: "m"}
	if err := lim.Allow(context.Background(), key); err != nil {
		t.Fatal(err)
	}
	if err := lim.Allow(context.Background(), key); err != nil {
		t.Fatal(err)
	}
	if err := lim.Allow(context.Background(), key); !errors.Is(err, ErrLimited) {
		t.Fatalf("want limited, got %v", err)
	}
}

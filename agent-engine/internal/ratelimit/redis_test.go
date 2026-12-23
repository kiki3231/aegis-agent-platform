package ratelimit

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func TestRedisLimiterAtomicSingleScript(t *testing.T) {
	mr := miniredis.RunT(t)
	cli := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer cli.Close()

	rl := NewRedisLimiterFromClient(cli, Config{
		Global: 3,
		User:   1,
		Agent:  10,
		Model:  10,
		Window: time.Minute,
	})
	ctx := context.Background()

	// u1 首次通过
	if err := rl.Allow(ctx, Key{User: "u1", Agent: "a1", Model: "m1"}); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	// u1 第二次被 user 维度拒绝，且不应污染 global 配额（global 仍为 1）
	err := rl.Allow(ctx, Key{User: "u1", Agent: "a1", Model: "m1"})
	if !errors.Is(err, ErrLimited) {
		t.Fatalf("want ErrLimited, got %v", err)
	}
	g, _ := cli.Get(ctx, "rl:global:all").Int()
	if g != 1 {
		t.Fatalf("rejected request must not increment global counter; got %d want 1", g)
	}

	// u2、u3 仍可正常消耗剩余的 2 个 global 配额
	if err := rl.Allow(ctx, Key{User: "u2", Agent: "a1", Model: "m1"}); err != nil {
		t.Fatalf("u2 should pass: %v", err)
	}
	if err := rl.Allow(ctx, Key{User: "u3", Agent: "a1", Model: "m1"}); err != nil {
		t.Fatalf("u3 should pass: %v", err)
	}
	// u4 被 global 维度拒绝
	if err := rl.Allow(ctx, Key{User: "u4", Agent: "a1", Model: "m1"}); !errors.Is(err, ErrLimited) {
		t.Fatalf("u4 should hit global limit, got %v", err)
	}
}

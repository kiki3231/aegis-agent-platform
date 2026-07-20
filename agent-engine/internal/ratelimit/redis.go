package ratelimit

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

const keyPrefix = "rl:"

// RedisLimiter 固定窗口计数；Ping/脚本失败 → fail-closed（ErrUnavailable）。
type RedisLimiter struct {
	client *redis.Client
	cfg    Config
}

func NewRedisLimiter(addr string, cfg Config) (*RedisLimiter, error) {
	client := redis.NewClient(&redis.Options{Addr: addr})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := client.Ping(ctx).Err(); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	if cfg.Window <= 0 {
		cfg.Window = time.Minute
	}
	return &RedisLimiter{client: client, cfg: cfg}, nil
}

func NewRedisLimiterFromClient(client *redis.Client, cfg Config) *RedisLimiter {
	if cfg.Window <= 0 {
		cfg.Window = time.Minute
	}
	return &RedisLimiter{client: client, cfg: cfg}
}

func (r *RedisLimiter) Close() error {
	if r == nil || r.client == nil {
		return nil
	}
	return r.client.Close()
}

var allowScript = redis.NewScript(`
local n = redis.call('INCR', KEYS[1])
if n == 1 then
  redis.call('PEXPIRE', KEYS[1], tonumber(ARGV[2]))
end
if n > tonumber(ARGV[1]) then
  return 0
end
return 1
`)

func (r *RedisLimiter) Allow(ctx context.Context, key Key) error {
	if err := r.client.Ping(ctx).Err(); err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	windowMs := int(r.cfg.Window / time.Millisecond)
	if windowMs < 1 {
		windowMs = 60000
	}
	checks := []struct {
		dim   Dimension
		id    string
		limit int
	}{
		{DimGlobal, "all", r.cfg.Global},
		{DimUser, nonempty(key.User), r.cfg.User},
		{DimAgent, nonempty(key.Agent), r.cfg.Agent},
		{DimModel, nonempty(key.Model), r.cfg.Model},
	}
	for _, c := range checks {
		if c.limit <= 0 {
			continue
		}
		rk := fmt.Sprintf("%s%s:%s", keyPrefix, c.dim, c.id)
		ok, err := allowScript.Run(ctx, r.client, []string{rk}, c.limit, windowMs).Int()
		if err != nil {
			return fmt.Errorf("%w: %v", ErrUnavailable, err)
		}
		if ok == 0 {
			return fmt.Errorf("%w: %s", ErrLimited, c.dim)
		}
	}
	return nil
}

func nonempty(s string) string {
	if s == "" {
		return "_"
	}
	return s
}

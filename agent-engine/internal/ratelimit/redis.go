package ratelimit

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

const keyPrefix = "rl:"

// RedisLimiter 四级原子固定窗口限流：单次 Lua 脚本完成全部维度检查与递增（1 RTT）。
// 先检查所有维度是否超限，全部通过才递增，避免被拒绝请求污染其他维度配额；
// Redis 不可用时 fail-closed（ErrUnavailable）。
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

// multiAllowScript 在单次 Redis RTT 内原子校验所有启用的限流维度：
// KEYS[1..N]: 限流键；ARGV[1]: windowMs；ARGV[2..N+1]: 各维度上限；ARGV[N+2..2N+1]: 维度名。
// 返回 "ok" 或被拒绝的维度名。
var multiAllowScript = redis.NewScript(`
local n = #KEYS
local windowMs = tonumber(ARGV[1])
for i = 1, n do
  local limit = tonumber(ARGV[1 + i])
  local cur = tonumber(redis.call('GET', KEYS[i]) or '0')
  if cur >= limit then
    return ARGV[1 + n + i]
  end
end
for i = 1, n do
  local v = redis.call('INCR', KEYS[i])
  if v == 1 then
    redis.call('PEXPIRE', KEYS[i], windowMs)
  end
end
return 'ok'
`)

func (r *RedisLimiter) Allow(ctx context.Context, key Key) error {
	windowMs := int64(r.cfg.Window / time.Millisecond)
	if windowMs < 1 {
		windowMs = 60000
	}
	var keys []string
	limits := make([]any, 0, 9)
	dims := make([]any, 0, 4)
	limits = append(limits, windowMs)

	add := func(dim Dimension, id string, limit int) {
		if limit <= 0 {
			return
		}
		keys = append(keys, keyPrefix+string(dim)+":"+nonempty(id))
		limits = append(limits, limit)
		dims = append(dims, string(dim))
	}
	add(DimGlobal, "all", r.cfg.Global)
	add(DimUser, key.User, r.cfg.User)
	add(DimAgent, key.Agent, r.cfg.Agent)
	add(DimModel, key.Model, r.cfg.Model)

	if len(keys) == 0 {
		return nil
	}
	args := append(limits, dims...)
	res, err := multiAllowScript.Run(ctx, r.client, keys, args...).Text()
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	if res != "ok" {
		return fmt.Errorf("%w: %s", ErrLimited, res)
	}
	return nil
}

func nonempty(s string) string {
	if s == "" {
		return "_"
	}
	return s
}

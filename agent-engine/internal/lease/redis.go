package lease

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	keyPrefixLease = "run:lease:"
	keyPrefixFence = "run:fence:"
)

// RedisManager 基于 Redis 的 owner lease + fencing。
type RedisManager struct {
	client *redis.Client
}

// NewRedisManager 连接并 Ping；失败返回 ErrUnavailable 包装错误。
func NewRedisManager(addr string) (*RedisManager, error) {
	client := redis.NewClient(&redis.Options{Addr: addr})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := client.Ping(ctx).Err(); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	return &RedisManager{client: client}, nil
}

// NewRedisManagerFromClient 用于测试注入。
func NewRedisManagerFromClient(client *redis.Client) *RedisManager {
	return &RedisManager{client: client}
}

func (m *RedisManager) Close() error {
	return m.client.Close()
}

func (m *RedisManager) Ping(ctx context.Context) error {
	if err := m.client.Ping(ctx).Err(); err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	return nil
}

var acquireScript = redis.NewScript(`
local token = redis.call('INCR', KEYS[2])
local ok = redis.call('SET', KEYS[1], ARGV[1] .. ':' .. token, 'NX', 'EX', tonumber(ARGV[2]))
if ok then
  return token
end
return nil
`)

var renewScript = redis.NewScript(`
local cur = redis.call('GET', KEYS[1])
if cur == ARGV[1] then
  redis.call('EXPIRE', KEYS[1], tonumber(ARGV[2]))
  return 1
end
return 0
`)

var releaseScript = redis.NewScript(`
if redis.call('GET', KEYS[1]) == ARGV[1] then
  return redis.call('DEL', KEYS[1])
end
return 0
`)

func leaseKey(runID string) string { return keyPrefixLease + runID }
func fenceKey(runID string) string { return keyPrefixFence + runID }

func (m *RedisManager) Acquire(ctx context.Context, runID, ownerID string, ttl time.Duration) (Handle, error) {
	if runID == "" || ownerID == "" {
		return Handle{}, fmt.Errorf("lease: runID and ownerID required")
	}
	if ttl <= 0 {
		ttl = 30 * time.Second
	}
	sec := int(ttl.Seconds())
	if sec < 1 {
		sec = 1
	}
	res, err := acquireScript.Run(ctx, m.client, []string{leaseKey(runID), fenceKey(runID)}, ownerID, sec).Result()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return Handle{}, ErrNotAcquired
		}
		return Handle{}, mapRedisErr(err)
	}
	token, err := toInt64(res)
	if err != nil {
		return Handle{}, err
	}
	return Handle{RunID: runID, OwnerID: ownerID, Token: token, TTL: ttl}, nil
}

func (m *RedisManager) Renew(ctx context.Context, h Handle) error {
	sec := int(h.TTL.Seconds())
	if sec < 1 {
		sec = 1
	}
	n, err := renewScript.Run(ctx, m.client, []string{leaseKey(h.RunID)}, h.Value(), sec).Int64()
	if err != nil {
		return mapRedisErr(err)
	}
	if n != 1 {
		return ErrFenced
	}
	return nil
}

func (m *RedisManager) Release(ctx context.Context, h Handle) error {
	_, err := releaseScript.Run(ctx, m.client, []string{leaseKey(h.RunID)}, h.Value()).Result()
	if err != nil {
		return mapRedisErr(err)
	}
	return nil
}

func (m *RedisManager) Assert(ctx context.Context, h Handle) error {
	cur, err := m.client.Get(ctx, leaseKey(h.RunID)).Result()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return ErrFenced
		}
		return mapRedisErr(err)
	}
	if cur != h.Value() {
		return ErrFenced
	}
	return nil
}

func mapRedisErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, redis.Nil) {
		return err
	}
	return fmt.Errorf("%w: %v", ErrUnavailable, err)
}

func toInt64(v any) (int64, error) {
	switch t := v.(type) {
	case int64:
		return t, nil
	case string:
		return strconv.ParseInt(t, 10, 64)
	default:
		return 0, fmt.Errorf("lease: unexpected token type %T", v)
	}
}

// ParseValue 解析 owner:token（测试/调试用）。
func ParseValue(v string) (owner string, token int64, err error) {
	i := strings.LastIndex(v, ":")
	if i <= 0 {
		return "", 0, fmt.Errorf("invalid lease value")
	}
	token, err = strconv.ParseInt(v[i+1:], 10, 64)
	if err != nil {
		return "", 0, err
	}
	return v[:i], token, nil
}

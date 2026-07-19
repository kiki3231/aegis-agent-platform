package toolinv

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

const dedupKeyPrefix = "tool:idem:"

// Deduper 幂等去重骨架。副作用工具在执行前必须拿到槽位；Redis 不可用时 fail-closed。
type Deduper interface {
	// Begin 尝试占用幂等槽。
	// cached!=nil 表示终态命中（可直接回放）；err 为 ErrInFlight / ErrUnknownNoRetry / ErrDedupUnavailable。
	Begin(ctx context.Context, key string, ttl time.Duration) (cached *DedupRecord, err error)
	// Finish 写入终态结果（SUCCEEDED 可带 body；UNKNOWN/FAILED 清空 body）。
	Finish(ctx context.Context, key string, status Status, body string, ttl time.Duration) error
}

// DedupRecord Redis 中缓存的终态记录。
type DedupRecord struct {
	Status Status
	Body   string
}

// RedisDeduper 基于 Redis SET NX 的去重骨架。
type RedisDeduper struct {
	client *redis.Client
}

func NewRedisDeduper(client *redis.Client) *RedisDeduper {
	return &RedisDeduper{client: client}
}

// NewRedisDeduperAddr 连接并 Ping；失败返回 ErrDedupUnavailable。
func NewRedisDeduperAddr(addr string) (*RedisDeduper, error) {
	client := redis.NewClient(&redis.Options{Addr: addr})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := client.Ping(ctx).Err(); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("%w: %v", ErrDedupUnavailable, err)
	}
	return &RedisDeduper{client: client}, nil
}

func (d *RedisDeduper) Close() error {
	if d == nil || d.client == nil {
		return nil
	}
	return d.client.Close()
}

func dedupKey(key string) string { return dedupKeyPrefix + key }

// FAILED 允许同键重试占用；SUCCEEDED/UNKNOWN/RUNNING 原样返回。
var beginScript = redis.NewScript(`
local cur = redis.call('GET', KEYS[1])
if cur then
  if string.sub(cur, 1, 7) == 'FAILED:' then
    redis.call('SET', KEYS[1], 'RUNNING:', 'EX', tonumber(ARGV[1]))
    return nil
  end
  return cur
end
redis.call('SET', KEYS[1], 'RUNNING:', 'EX', tonumber(ARGV[1]))
return nil
`)

func (d *RedisDeduper) Begin(ctx context.Context, key string, ttl time.Duration) (*DedupRecord, error) {
	if key == "" {
		return nil, fmt.Errorf("dedup key required")
	}
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}
	sec := int(ttl.Seconds())
	if sec < 1 {
		sec = 1
	}
	res, err := beginScript.Run(ctx, d.client, []string{dedupKey(key)}, sec).Result()
	if err != nil {
		if err == redis.Nil {
			return nil, nil // 新占用成功
		}
		return nil, fmt.Errorf("%w: %v", ErrDedupUnavailable, err)
	}
	if res == nil {
		return nil, nil
	}
	s, ok := res.(string)
	if !ok {
		return nil, fmt.Errorf("%w: unexpected redis type", ErrDedupUnavailable)
	}
	return parseDedupValue(s)
}

func (d *RedisDeduper) Finish(ctx context.Context, key string, status Status, body string, ttl time.Duration) error {
	if key == "" {
		return nil
	}
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	val := encodeDedupValue(status, body)
	if err := d.client.Set(ctx, dedupKey(key), val, ttl).Err(); err != nil {
		return fmt.Errorf("%w: %v", ErrDedupUnavailable, err)
	}
	return nil
}

func encodeDedupValue(status Status, body string) string {
	switch status {
	case Succeeded:
		return "SUCCEEDED:" + body
	case Failed:
		return "FAILED:"
	case Unknown:
		return "UNKNOWN:"
	case Running, Prepared:
		return "RUNNING:"
	default:
		return string(status) + ":"
	}
}

func parseDedupValue(s string) (*DedupRecord, error) {
	idx := -1
	for i := 0; i < len(s); i++ {
		if s[i] == ':' {
			idx = i
			break
		}
	}
	if idx < 0 {
		return &DedupRecord{Status: Status(s)}, nil
	}
	st := Status(s[:idx])
	body := s[idx+1:]
	switch st {
	case Running, Prepared:
		return nil, ErrInFlight
	case Unknown:
		return nil, ErrUnknownNoRetry
	case Succeeded, Failed:
		return &DedupRecord{Status: st, Body: body}, nil
	default:
		return &DedupRecord{Status: st, Body: body}, nil
	}
}

// MemoryDeduper 进程内去重（单测 / Redis 未注入时的只读路径辅助）。
type MemoryDeduper struct {
	m map[string]string
}

func NewMemoryDeduper() *MemoryDeduper {
	return &MemoryDeduper{m: make(map[string]string)}
}

func (d *MemoryDeduper) Begin(_ context.Context, key string, _ time.Duration) (*DedupRecord, error) {
	if key == "" {
		return nil, fmt.Errorf("dedup key required")
	}
	if cur, ok := d.m[key]; ok {
		if len(cur) >= 7 && cur[:7] == "FAILED:" {
			d.m[key] = "RUNNING:"
			return nil, nil
		}
		return parseDedupValue(cur)
	}
	d.m[key] = "RUNNING:"
	return nil, nil
}

func (d *MemoryDeduper) Finish(_ context.Context, key string, status Status, body string, _ time.Duration) error {
	if key == "" {
		return nil
	}
	d.m[key] = encodeDedupValue(status, body)
	return nil
}

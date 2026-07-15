package store

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
)

// RedisResultStore planner.ResultStore 的 Redis 实现（完整工具结果外置）
type RedisResultStore struct {
	client *redis.Client
}

// NewRedisResultStore 连接失败返回 error，调用方降级为内存实现
func NewRedisResultStore(addr string) (*RedisResultStore, error) {
	client := redis.NewClient(&redis.Options{Addr: addr})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := client.Ping(ctx).Err(); err != nil {
		return nil, err
	}
	return &RedisResultStore{client: client}, nil
}

func (s *RedisResultStore) Save(ctx context.Context, key, value string, ttl time.Duration) error {
	return s.client.Set(ctx, key, value, ttl).Err()
}

func (s *RedisResultStore) Load(ctx context.Context, key string) (string, error) {
	return s.client.Get(ctx, key).Result()
}

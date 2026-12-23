package store

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
)

// NewSharedRedisClient 创建统一调优的 Redis 连接池，供 lease / ratelimit / toolinv / resultStore / controlbus 共享。
// 避免每个子系统各自维护独立连接池造成连接与 FD 浪费。
func NewSharedRedisClient(addr string) (*redis.Client, error) {
	client := redis.NewClient(&redis.Options{
		Addr:         addr,
		PoolSize:     64,
		MinIdleConns: 8,
		DialTimeout:  3 * time.Second,
		ReadTimeout:  3 * time.Second,
		WriteTimeout: 3 * time.Second,
		PoolTimeout:  2 * time.Second,
	})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := client.Ping(ctx).Err(); err != nil {
		_ = client.Close()
		return nil, err
	}
	return client, nil
}

// RedisResultStore planner.ResultStore 的 Redis 实现（完整工具结果外置）
type RedisResultStore struct {
	client *redis.Client
}

// NewRedisResultStore 连接失败返回 error，调用方降级为内存实现
func NewRedisResultStore(addr string) (*RedisResultStore, error) {
	client, err := NewSharedRedisClient(addr)
	if err != nil {
		return nil, err
	}
	return &RedisResultStore{client: client}, nil
}

// NewRedisResultStoreFromClient 复用已有共享 Redis 连接池。
func NewRedisResultStoreFromClient(client *redis.Client) *RedisResultStore {
	return &RedisResultStore{client: client}
}

func (s *RedisResultStore) Save(ctx context.Context, key, value string, ttl time.Duration) error {
	return s.client.Set(ctx, key, value, ttl).Err()
}

func (s *RedisResultStore) Load(ctx context.Context, key string) (string, error) {
	return s.client.Get(ctx, key).Result()
}

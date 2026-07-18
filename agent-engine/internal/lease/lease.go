// Package lease 提供 run owner 租约与 fencing token。
// Redis 不可用时 fail-closed：禁止无锁执行。
package lease

import (
	"context"
	"errors"
	"fmt"
	"time"
)

var (
	// ErrNotAcquired 租约被其他 owner 持有或无法获得。
	ErrNotAcquired = errors.New("lease: not acquired")
	// ErrFenced fencing token 已失效（旧 owner 被取代）。
	ErrFenced = errors.New("lease: fenced")
	// ErrUnavailable Redis/后端不可用，fail-closed。
	ErrUnavailable = errors.New("lease: unavailable")
)

// Handle 一次成功获取的租约凭证。
type Handle struct {
	RunID   string
	OwnerID string
	Token   int64
	TTL     time.Duration
}

// Value Redis 中存储的 lease value：owner:token。
func (h Handle) Value() string {
	return fmt.Sprintf("%s:%d", h.OwnerID, h.Token)
}

// Manager run owner 租约管理。
type Manager interface {
	// Acquire 获取 run 的 owner 租约并分配 fencing token。
	Acquire(ctx context.Context, runID, ownerID string, ttl time.Duration) (Handle, error)
	// Renew 续租；token 不匹配返回 ErrFenced。
	Renew(ctx context.Context, h Handle) error
	// Release 仅当仍持有相同 token 时释放。
	Release(ctx context.Context, h Handle) error
	// Assert 校验当前仍持有租约；否则 ErrFenced / ErrUnavailable。
	Assert(ctx context.Context, h Handle) error
	// Ping 健康检查；失败表示不可用于执行。
	Ping(ctx context.Context) error
}

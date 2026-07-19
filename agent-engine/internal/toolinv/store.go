package toolinv

import (
	"context"
	"encoding/json"
	"time"
)

// Invocation 一次工具调用的审计记录（对应 tool_invocations）。
type Invocation struct {
	ID             string
	RunID          string
	ToolName       string
	CallID         string
	Status         Status
	IdempotencyKey string
	Arguments      json.RawMessage
	ResultDigest   string
	ResultBody     string // 成功时缓存 observation，供幂等命中回放；可截断
	ErrorMessage   string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// PrepareParams 创建 PREPARED 记录的入参。
type PrepareParams struct {
	ID             string
	RunID          string
	ToolName       string
	CallID         string
	IdempotencyKey string
	Arguments      json.RawMessage
}

// Store 工具调用持久化。幂等键冲突时返回已有记录（created=false）。
type Store interface {
	// Prepare 插入 PREPARED；相同 idempotency_key 复用已有行。
	Prepare(ctx context.Context, p PrepareParams) (inv *Invocation, created bool, err error)
	// UpdateStatus 带 CAS 的状态转换，并可选写入 digest/body/error。
	UpdateStatus(ctx context.Context, id string, from, to Status, resultDigest, resultBody, errMsg string) error
	// ResetForRetry 将 FAILED 重置为 PREPARED，供明确失败后同幂等键重试。
	ResetForRetry(ctx context.Context, id string) error
	GetByID(ctx context.Context, id string) (*Invocation, error)
	GetByIdempotencyKey(ctx context.Context, key string) (*Invocation, error)
}

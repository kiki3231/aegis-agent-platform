// Package runstore 持久化 Agent 运行与事件，支持 request_id 幂等建 run。
package runstore

import (
	"context"
	"time"

	"github.com/agent-platform/agent-engine/internal/runstatus"
)

// Run 一次 Chat 执行的持久化记录。
type Run struct {
	ID                 string
	RequestID          string
	SessionID          string
	AgentID            string
	AgentVersion       int32
	Status             runstatus.Status
	DefinitionSnapshot []byte
	DefinitionHash     string
	UserMessage        string
	TraceID            string
	LastEventSeq       int64
	FencingToken       int64
	ErrorCode          string
	ErrorMessage       string
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// Event 持久化运行事件。
type Event struct {
	RunID        string
	EventSeq     int64
	EventType    string
	Data         []byte
	AgentName    string
	RunStatus    runstatus.Status
	FencingToken int64
	CreatedAt    time.Time
}

// CheckpointKind 安全检查点类型（LLM/工具前后）。
const (
	CheckpointPreLLM   = "pre_llm"
	CheckpointPostLLM  = "post_llm"
	CheckpointPreTool  = "pre_tool"
	CheckpointPostTool = "post_tool"
)

// Checkpoint 安全检查点记录。
type Checkpoint struct {
	RunID         string
	CheckpointSeq int64
	Kind          string
	Payload       []byte
	CreatedAt     time.Time
}

// CreateParams 创建 run 的入参。
type CreateParams struct {
	ID                 string
	RequestID          string
	SessionID          string
	AgentID            string
	AgentVersion       int32
	DefinitionSnapshot []byte
	DefinitionHash     string
	UserMessage        string
	TraceID            string
	// InitialCheckpoint is inserted atomically with a newly created run.
	// Existing request IDs retain their original checkpoint and inputs.
	InitialCheckpoint *Checkpoint
}

// Store 运行持久化接口。
type Store interface {
	// CreateOrGet 按 request_id 幂等创建。created=true 表示新建。
	// 相同 request_id 永远返回同一条 run，不会插入第二行。
	CreateOrGet(ctx context.Context, p CreateParams) (run *Run, created bool, err error)
	GetByRequestID(ctx context.Context, requestID string) (*Run, error)
	GetByID(ctx context.Context, runID string) (*Run, error)
	UpdateStatus(ctx context.Context, runID string, from, to runstatus.Status, errCode, errMsg string) error
	AppendEvent(ctx context.Context, e Event) error
	// AppendEventsBatch 在单事务与单次 fencing 检查内批量追加同一 run 的事件。
	AppendEventsBatch(ctx context.Context, events []Event) error
	ListEventsAfter(ctx context.Context, runID string, afterSeq int64) ([]Event, error)
	// SaveCheckpoint 追加安全检查点（checkpoint_seq 单调递增）。
	SaveCheckpoint(ctx context.Context, runID, kind string, payload []byte) (Checkpoint, error)
	// LatestCheckpoint 返回最近检查点；无则 ErrNotFound。
	LatestCheckpoint(ctx context.Context, runID string) (*Checkpoint, error)
	// ListNonTerminalUpdatedBefore 列出 updated_at < before 的非终态 run（恢复扫描用）。
	ListNonTerminalUpdatedBefore(ctx context.Context, before time.Time) ([]Run, error)
}

// Ownership identifies a lease acquisition registered in durable storage.
// A successful claim is required before an owned execution can mutate a run.
type Ownership struct {
	RunID string
	Token int64
}

// OwnedStore adds durable fencing without changing legacy bootstrap methods.
// Legacy mutations are authorized only while the stored token is zero.
type OwnedStore interface {
	Store
	ClaimOwnership(ctx context.Context, owner Ownership) (*Run, error)
	UpdateStatusOwned(ctx context.Context, owner Ownership, from, to runstatus.Status, errCode, errMsg string) error
	SaveCheckpointOwned(ctx context.Context, owner Ownership, kind string, payload []byte) (Checkpoint, error)
}

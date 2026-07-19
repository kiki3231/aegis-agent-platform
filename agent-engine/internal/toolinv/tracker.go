package toolinv

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
)

const maxResultBody = 8 * 1024

// BeginParams Tracker.Begin 入参。
type BeginParams struct {
	RunID      string
	SessionID  string
	ToolName   string
	CallID     string
	Arguments  json.RawMessage
	ToolKeyTpl string
	SideEffect bool
}

// BeginResult Tracker.Begin 出参。
type BeginResult struct {
	Invocation     *Invocation
	IdempotencyKey string
	Cached         bool
	CachedOutput   string
}

// Tracker 编排：幂等键 → Redis 去重 → PG 审计状态机。
type Tracker struct {
	store Store
	dedup Deduper
}

func NewTracker(store Store, dedup Deduper) *Tracker {
	return &Tracker{store: store, dedup: dedup}
}

// Begin 创建/复用调用记录并进入 RUNNING；命中成功缓存则 Cached=true。
func (t *Tracker) Begin(ctx context.Context, p BeginParams) (*BeginResult, error) {
	if t == nil || t.store == nil {
		return nil, fmt.Errorf("toolinv tracker not configured")
	}
	if p.RunID == "" || p.ToolName == "" {
		return nil, fmt.Errorf("run_id and tool_name required")
	}

	key := BuildIdempotencyKey(p.ToolKeyTpl, KeyParams{
		RunID: p.RunID, SessionID: p.SessionID,
		ToolName: p.ToolName, CallID: p.CallID, Arguments: p.Arguments,
	})

	// 副作用工具：Redis 去重 fail-closed
	if p.SideEffect {
		if t.dedup == nil {
			return nil, ErrDedupUnavailable
		}
		cached, err := t.dedup.Begin(ctx, key, 10*time.Minute)
		if err != nil {
			return nil, err
		}
		if cached != nil && cached.Status == Succeeded {
			return &BeginResult{
				IdempotencyKey: key,
				Cached:         true,
				CachedOutput:   cached.Body,
			}, nil
		}
	}

	if existing, err := t.store.GetByIdempotencyKey(ctx, key); err == nil {
		return t.resumeExisting(ctx, key, existing)
	} else if err != ErrNotFound {
		return nil, err
	}

	inv, created, err := t.store.Prepare(ctx, PrepareParams{
		ID:             uuid.NewString(),
		RunID:          p.RunID,
		ToolName:       p.ToolName,
		CallID:         p.CallID,
		IdempotencyKey: key,
		Arguments:      p.Arguments,
	})
	if err != nil {
		return nil, err
	}
	if !created {
		return t.resumeExisting(ctx, key, inv)
	}

	if err := t.store.UpdateStatus(ctx, inv.ID, Prepared, Running, "", "", ""); err != nil {
		return nil, err
	}
	inv.Status = Running
	return &BeginResult{Invocation: inv, IdempotencyKey: key}, nil
}

func (t *Tracker) resumeExisting(ctx context.Context, key string, inv *Invocation) (*BeginResult, error) {
	switch inv.Status {
	case Succeeded:
		out := inv.ResultBody
		if out == "" {
			out = fmt.Sprintf(`{"idempotent":true,"digest":%q}`, inv.ResultDigest)
		}
		return &BeginResult{Invocation: inv, IdempotencyKey: key, Cached: true, CachedOutput: out}, nil
	case Unknown:
		return nil, ErrUnknownNoRetry
	case Running:
		return nil, ErrInFlight
	case Failed:
		if err := t.store.ResetForRetry(ctx, inv.ID); err != nil {
			return nil, err
		}
		inv.Status = Prepared
	case Prepared:
		// 继续推进
	}
	if inv.Status == Prepared {
		if err := t.store.UpdateStatus(ctx, inv.ID, Prepared, Running, "", "", ""); err != nil {
			return nil, err
		}
		inv.Status = Running
	}
	return &BeginResult{Invocation: inv, IdempotencyKey: key}, nil
}

// Complete 将 RUNNING 推进到终态并回写 digest/body；同步 Redis 去重终态。
func (t *Tracker) Complete(ctx context.Context, inv *Invocation, to Status, output string, execErr error) error {
	if t == nil || t.store == nil || inv == nil {
		return nil
	}
	if !Terminal(to) {
		to = ClassifyOutcome(execErr, true)
	}
	digest := ""
	body := ""
	errMsg := ""
	if execErr != nil {
		errMsg = execErr.Error()
		digest = "error:" + truncate(errMsg, 200)
	} else {
		sum := sha256.Sum256([]byte(output))
		digest = hex.EncodeToString(sum[:8])
		body = truncate(output, maxResultBody)
	}
	from := inv.Status
	if from != Running {
		from = Running
	}
	if err := t.store.UpdateStatus(ctx, inv.ID, from, to, digest, body, errMsg); err != nil {
		return err
	}
	inv.Status = to
	inv.ResultDigest = digest
	inv.ResultBody = body
	inv.ErrorMessage = errMsg

	if t.dedup != nil && inv.IdempotencyKey != "" {
		ttl := 24 * time.Hour
		if to == Failed {
			ttl = 5 * time.Minute
		}
		_ = t.dedup.Finish(ctx, inv.IdempotencyKey, to, body, ttl)
	}
	return nil
}

func truncate(s string, n int) string {
	if n <= 0 || len(s) <= n {
		return s
	}
	return s[:n]
}

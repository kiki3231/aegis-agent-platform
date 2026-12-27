package planner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"github.com/agent-platform/agent-engine/internal/lease"
	"github.com/agent-platform/agent-engine/internal/llm"
	"github.com/agent-platform/agent-engine/internal/metrics"
	"github.com/agent-platform/agent-engine/internal/runstore"
)

// CheckpointSink 安全检查点写入抽象（由 runstore 适配）。
type CheckpointSink interface {
	Save(ctx context.Context, kind string, payload []byte) error
}

// CheckpointSinkFunc 函数适配。
type CheckpointSinkFunc func(ctx context.Context, kind string, payload []byte) error

var ErrInvalidCheckpoint = errors.New("invalid checkpoint")

// LoadResumeState distinguishes an absent checkpoint from an unreadable one.
// Starting over after a read or decode failure could repeat external effects.
func LoadResumeState(ctx context.Context, store interface {
	LatestCheckpoint(context.Context, string) (*runstore.Checkpoint, error)
}, runID string) (*ResumeState, error) {
	cp, err := store.LatestCheckpoint(ctx, runID)
	if errors.Is(err, runstore.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load checkpoint: %w", err)
	}
	if cp == nil {
		return nil, fmt.Errorf("%w: empty checkpoint result", ErrInvalidCheckpoint)
	}
	state, err := DecodeResumeState(cp.Kind, cp.Payload)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidCheckpoint, err)
	}
	slog.Info("checkpoint_loaded", "run_id", runID, "kind", cp.Kind, "seq", cp.CheckpointSeq)
	return state, nil
}

func (f CheckpointSinkFunc) Save(ctx context.Context, kind string, payload []byte) error {
	return f(ctx, kind, payload)
}

// ResumeState 从最近安全检查点恢复的执行状态。
// 注意：这不是完整显式状态机；仅承载恢复所需字段。
type ResumeState struct {
	Messages          []llm.Message  `json:"messages"`
	NextIteration     int            `json:"next_iteration"`
	SkipLLM           bool           `json:"skip_llm,omitempty"` // post_llm：重做工具执行
	FinalAnswer       string         `json:"final_answer,omitempty"`
	LastCallSig       string         `json:"last_call_sig,omitempty"`
	RepeatCount       int            `json:"repeat_count,omitempty"`
	ConvergedInjected bool           `json:"converged_injected,omitempty"`
	FencingToken      int64          `json:"fencing_token,omitempty"`
	PendingToolCalls  []llm.ToolCall `json:"pending_tool_calls,omitempty"`
}

// CheckpointPayload 写入 run_checkpoints.payload 的结构。
type CheckpointPayload struct {
	Messages          []llm.Message  `json:"messages"`
	Iteration         int            `json:"iteration"`
	LastCallSig       string         `json:"last_call_sig,omitempty"`
	RepeatCount       int            `json:"repeat_count,omitempty"`
	ConvergedInjected bool           `json:"converged_injected,omitempty"`
	ToolCallID        string         `json:"tool_call_id,omitempty"`
	ToolCalls         []llm.ToolCall `json:"tool_calls,omitempty"`
	FencingToken      int64          `json:"fencing_token,omitempty"`
}

func encodeCheckpoint(p CheckpointPayload) []byte {
	b, _ := json.Marshal(p)
	return b
}

// DecodeResumeState 从检查点 kind+payload 解析恢复状态（at-least-once，允许重做安全点步骤）。
func DecodeResumeState(kind string, payload []byte) (*ResumeState, error) {
	var p CheckpointPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return nil, err
	}
	if len(p.Messages) == 0 || p.Iteration < 1 || p.RepeatCount < 0 || p.FencingToken < 0 {
		return nil, errors.New("checkpoint requires history, a positive iteration and nonnegative counters")
	}
	rs := &ResumeState{
		Messages:          p.Messages,
		NextIteration:     p.Iteration,
		LastCallSig:       p.LastCallSig,
		RepeatCount:       p.RepeatCount,
		ConvergedInjected: p.ConvergedInjected,
		FencingToken:      p.FencingToken,
	}
	switch kind {
	case runstore.CheckpointPreLLM, runstore.CheckpointPreTool:
		// 重跑该步（LLM 或工具）
		rs.NextIteration = p.Iteration
		if kind == runstore.CheckpointPreTool {
			if len(p.ToolCalls) == 0 {
				return nil, errors.New("pre_tool checkpoint has no pending calls")
			}
			rs.SkipLLM = true
			rs.PendingToolCalls = p.ToolCalls
		}
	case runstore.CheckpointPostLLM:
		if p.Messages[len(p.Messages)-1].Role != "assistant" {
			return nil, errors.New("post_llm checkpoint has no assistant response")
		}
		// LLM 已完成：若有 tool_calls 则重做工具；否则视为已有最终回答
		if len(p.ToolCalls) > 0 {
			rs.SkipLLM = true
			rs.PendingToolCalls = p.ToolCalls
			rs.NextIteration = p.Iteration
		} else {
			rs.FinalAnswer = lastAssistantContent(p.Messages)
			rs.NextIteration = p.Iteration
		}
	case runstore.CheckpointPostTool:
		rs.NextIteration = p.Iteration + 1
		if rs.NextIteration <= p.Iteration {
			return nil, errors.New("checkpoint iteration overflows")
		}
	default:
		return nil, fmt.Errorf("unsupported checkpoint kind %q", kind)
	}
	return rs, nil
}

// saveCheckpoint 写入安全检查点。lease 失效（ErrFenced）必须上抛以立即中止循环；
// 普通存储失败记日志与指标；pre_llm / pre_tool 边界失败即中止，避免无检查点继续副作用。
func (r *ReactLoop) saveCheckpoint(ctx context.Context, sink CheckpointSink, kind string, p CheckpointPayload) error {
	if sink == nil {
		return nil
	}
	err := sink.Save(ctx, kind, encodeCheckpoint(p))
	if err == nil {
		return nil
	}
	if errors.Is(err, lease.ErrFenced) {
		return fmt.Errorf("checkpoint fencing: %w", err)
	}
	metrics.CheckpointPersistFailed.Inc()
	slog.Error("checkpoint_persist_failed", "kind", kind, "err", err)
	switch kind {
	case runstore.CheckpointPreLLM, runstore.CheckpointPreTool:
		return fmt.Errorf("checkpoint save failed at %s: %w", kind, err)
	default:
		// post_*：已越过危险边界，记录后允许继续，依赖事件落库与恢复扫描兜底
		return nil
	}
}

func lastAssistantContent(msgs []llm.Message) string {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "assistant" {
			return msgs[i].Content
		}
	}
	return ""
}

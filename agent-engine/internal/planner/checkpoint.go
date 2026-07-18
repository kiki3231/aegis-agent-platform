package planner

import (
	"context"
	"encoding/json"

	"github.com/agent-platform/agent-engine/internal/llm"
	"github.com/agent-platform/agent-engine/internal/runstore"
)

// CheckpointSink 安全检查点写入抽象（由 runstore 适配）。
type CheckpointSink interface {
	Save(ctx context.Context, kind string, payload []byte) error
}

// CheckpointSinkFunc 函数适配。
type CheckpointSinkFunc func(ctx context.Context, kind string, payload []byte) error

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
			rs.SkipLLM = true
			rs.PendingToolCalls = p.ToolCalls
		}
	case runstore.CheckpointPostLLM:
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
	default:
		if rs.NextIteration < 1 {
			rs.NextIteration = 1
		}
	}
	return rs, nil
}

func (r *ReactLoop) saveCheckpoint(ctx context.Context, sink CheckpointSink, kind string, p CheckpointPayload) {
	if sink == nil {
		return
	}
	_ = sink.Save(ctx, kind, encodeCheckpoint(p))
}

func lastAssistantContent(msgs []llm.Message) string {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "assistant" {
			return msgs[i].Content
		}
	}
	return ""
}

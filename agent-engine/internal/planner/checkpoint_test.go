package planner

import (
	"encoding/json"
	"testing"

	"github.com/agent-platform/agent-engine/internal/llm"
	"github.com/agent-platform/agent-engine/internal/runstore"
)

func TestDecodeResumeStatePreLLM(t *testing.T) {
	p := CheckpointPayload{
		Messages:  []llm.Message{{Role: "user", Content: "hi"}},
		Iteration: 2,
	}
	b, _ := json.Marshal(p)
	rs, err := DecodeResumeState(runstore.CheckpointPreLLM, b)
	if err != nil {
		t.Fatal(err)
	}
	if rs.NextIteration != 2 || rs.SkipLLM || rs.FinalAnswer != "" {
		t.Fatalf("%+v", rs)
	}
}

func TestDecodeResumeStatePostLLMWithTools(t *testing.T) {
	calls := []llm.ToolCall{{ID: "1", Type: "function", Function: llm.FunctionCall{Name: "calc", Arguments: `{}`}}}
	p := CheckpointPayload{
		Messages:  []llm.Message{{Role: "assistant", Content: "", ToolCalls: calls}},
		Iteration: 1,
		ToolCalls: calls,
	}
	b, _ := json.Marshal(p)
	rs, err := DecodeResumeState(runstore.CheckpointPostLLM, b)
	if err != nil {
		t.Fatal(err)
	}
	if !rs.SkipLLM || len(rs.PendingToolCalls) != 1 {
		t.Fatalf("%+v", rs)
	}
}

func TestDecodeResumeStatePostLLMFinal(t *testing.T) {
	p := CheckpointPayload{
		Messages:  []llm.Message{{Role: "assistant", Content: "done"}},
		Iteration: 1,
	}
	b, _ := json.Marshal(p)
	rs, err := DecodeResumeState(runstore.CheckpointPostLLM, b)
	if err != nil {
		t.Fatal(err)
	}
	if rs.FinalAnswer != "done" {
		t.Fatalf("final=%q", rs.FinalAnswer)
	}
}

func TestDecodeResumeStatePostTool(t *testing.T) {
	p := CheckpointPayload{Messages: []llm.Message{{Role: "tool", Content: "1"}}, Iteration: 3}
	b, _ := json.Marshal(p)
	rs, err := DecodeResumeState(runstore.CheckpointPostTool, b)
	if err != nil {
		t.Fatal(err)
	}
	if rs.NextIteration != 4 {
		t.Fatalf("next=%d", rs.NextIteration)
	}
}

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

func TestDecodeResumeStateRejectsIncompleteExecutionState(t *testing.T) {
	for _, test := range []struct {
		name, kind, payload string
	}{
		{"null", runstore.CheckpointPreLLM, `null`},
		{"empty object", runstore.CheckpointPreLLM, `{}`},
		{"missing history", runstore.CheckpointPreLLM, `{"iteration":1}`},
		{"empty history", runstore.CheckpointPreLLM, `{"messages":[],"iteration":1}`},
		{"missing iteration", runstore.CheckpointPreLLM, `{"messages":[{"role":"user","content":"hi"}]}`},
		{"negative iteration", runstore.CheckpointPreLLM, `{"messages":[{"role":"user"}],"iteration":-1}`},
		{"negative repeat count", runstore.CheckpointPreLLM, `{"messages":[{"role":"user"}],"iteration":1,"repeat_count":-1}`},
		{"negative fencing token", runstore.CheckpointPreLLM, `{"messages":[{"role":"user"}],"iteration":1,"fencing_token":-1}`},
		{"missing pending tools", runstore.CheckpointPreTool, `{"messages":[{"role":"assistant"}],"iteration":1}`},
		{"missing LLM response", runstore.CheckpointPostLLM, `{"messages":[{"role":"user"}],"iteration":1}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			if state, err := DecodeResumeState(test.kind, []byte(test.payload)); err == nil {
				t.Fatalf("accepted incomplete checkpoint: %+v", state)
			}
		})
	}
}

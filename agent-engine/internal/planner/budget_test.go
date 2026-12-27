package planner

import (
	"context"
	"testing"

	"github.com/agent-platform/agent-engine/internal/llm"
	"github.com/agent-platform/agent-engine/internal/tool"
)

func TestReactCountsConvergenceUsageInSharedBudget(t *testing.T) {
	client := &scriptedLLM{steps: []llm.Response{
		{ToolCalls: []llm.ToolCall{{ID: "call", Function: llm.FunctionCall{Name: "calculator", Arguments: `{"expression":"6*7"}`}}}, Usage: llm.Usage{PromptTokens: 2, CompletionTokens: 1, TotalTokens: 3}},
		{Content: "42", Usage: llm.Usage{PromptTokens: 4, CompletionTokens: 3, TotalTokens: 7}},
	}}
	budget := &TokenBudget{Limit: 12}
	budget.Add(5)
	loop, _ := newTestLoop(client)
	emitter, _ := collectEvents()
	result, err := loop.Run(context.Background(), Options{
		SessionID: "session", Model: "test", MaxIterations: 1, TokenBudget: budget,
	}, []*tool.Tool{calcTool()}, nil, "calculate", emitter)
	if err != nil {
		t.Fatal(err)
	}
	if client.calls != 2 {
		t.Fatalf("LLM calls = %d, want normal plus convergence", client.calls)
	}
	if result.Usage != (llm.Usage{PromptTokens: 6, CompletionTokens: 4, TotalTokens: 10}) {
		t.Fatalf("result usage = %+v", result.Usage)
	}
	if budget.Used() != 15 {
		t.Fatalf("shared budget usage = %d, want 5 prior + 3 normal + 7 convergence", budget.Used())
	}
	if !budget.Exceeded() {
		t.Fatal("convergence did not update shared budget limit state")
	}
}

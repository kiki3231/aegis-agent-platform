package agent

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/agent-platform/agent-engine/internal/llm"
	"github.com/agent-platform/agent-engine/internal/planner"
	"github.com/agent-platform/agent-engine/internal/runstore"
)

func TestDelegatedWorkerKeepsRootCheckpointRecoverable(t *testing.T) {
	definition := &Definition{
		Mode: "supervisor", SystemPrompt: "root-system", MaxIterations: 5,
		Workers: []WorkerDef{{Name: "worker", Definition: &Definition{SystemPrompt: "worker-system", MaxIterations: 3}}},
	}
	client := &recordingLLM{steps: []llm.Response{
		{ToolCalls: []llm.ToolCall{{ID: "delegate", Type: "function", Function: llm.FunctionCall{Name: "delegate_to_worker", Arguments: `{"task":"worker task"}`}}}},
		{Content: "worker answer before interruption"},
	}}
	var mu sync.Mutex
	var latestKind string
	var latestPayload []byte
	sink := planner.CheckpointSinkFunc(func(_ context.Context, kind string, payload []byte) error {
		mu.Lock()
		defer mu.Unlock()
		latestKind, latestPayload = kind, append([]byte(nil), payload...)
		if strings.Contains(string(payload), "worker-system") {
			t.Error("worker state overwrote root checkpoint")
		}
		return nil
	})
	interrupted := errors.New("simulated interruption after worker completion")
	emitter := planner.EmitterFunc(func(_ context.Context, event planner.Event) error {
		if event.Type == planner.EventToolResult && event.AgentName == "" {
			return interrupted
		}
		return nil
	})
	runner := newTestRunner(client, 1)
	_, err := runner.Run(context.Background(), "session", "", definition, nil, "root question", nil, emitter,
		&RunExtras{RunID: "run", FencingToken: 37, Checkpoints: sink})
	if !errors.Is(err, interrupted) {
		t.Fatalf("error = %v, want simulated interruption", err)
	}
	if client.calls != 2 {
		t.Fatalf("calls before interruption = %d, want root then worker", client.calls)
	}
	mu.Lock()
	kind, payload := latestKind, append([]byte(nil), latestPayload...)
	mu.Unlock()
	if kind != runstore.CheckpointPreTool {
		t.Fatalf("latest checkpoint = %q, want root pre_tool", kind)
	}
	resume, err := planner.DecodeResumeState(kind, payload)
	if err != nil {
		t.Fatal(err)
	}
	if !resume.SkipLLM || len(resume.PendingToolCalls) != 1 || resume.PendingToolCalls[0].ID != "delegate" || resume.FinalAnswer != "" {
		t.Fatalf("root resume state = %+v", resume)
	}
	if resume.FencingToken != 37 {
		t.Fatalf("root fencing token = %d", resume.FencingToken)
	}
	recoveredClient := &recordingLLM{steps: []llm.Response{{Content: "worker answer after replay"}, {Content: "root final answer"}}}
	recoveredRunner := newTestRunner(recoveredClient, 1)
	recoveredEmitter, _ := collectEvents()
	result, err := recoveredRunner.Run(context.Background(), "session", "", definition, nil, "root question", nil, recoveredEmitter,
		&RunExtras{RunID: "run", FencingToken: 38, Checkpoints: sink, Resume: resume})
	if err != nil {
		t.Fatal(err)
	}
	if result.Answer != "root final answer" {
		t.Fatalf("recovered answer = %q", result.Answer)
	}
	if recoveredClient.calls != 2 {
		t.Fatalf("recovery calls = %d, want replayed worker then root", recoveredClient.calls)
	}
}

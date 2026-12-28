package recovery

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	agentrt "github.com/agent-platform/agent-engine/internal/agent"
	"github.com/agent-platform/agent-engine/internal/lease"
	"github.com/agent-platform/agent-engine/internal/llm"
	"github.com/agent-platform/agent-engine/internal/planner"
	"github.com/agent-platform/agent-engine/internal/runstatus"
	"github.com/agent-platform/agent-engine/internal/runstore"
	"github.com/agent-platform/agent-engine/internal/tool"
	"github.com/agent-platform/agent-engine/internal/tool/builtin"
)

type scriptedLLM struct {
	steps []llm.Response
	calls int
}

func (s *scriptedLLM) Chat(_ context.Context, _ llm.Request, onChunk func(llm.StreamChunk)) (*llm.Response, error) {
	idx := s.calls
	if idx >= len(s.steps) {
		idx = len(s.steps) - 1
	}
	s.calls++
	resp := s.steps[idx]
	if onChunk != nil && resp.Content != "" && len(resp.ToolCalls) == 0 {
		onChunk(llm.StreamChunk{ContentDelta: resp.Content})
	}
	return &resp, nil
}

func TestResumerDrivesRunToTerminalWithoutClient(t *testing.T) {
	ctx := context.Background()
	runs := runstore.NewMemoryStore()
	leases := lease.NewMemoryManager()

	snap := []byte(`{}`)
	run, _, err := runs.CreateOrGet(ctx, runstore.CreateParams{
		ID: "run-resume-1", RequestID: "req-resume-1", SessionID: "sess-r",
		DefinitionSnapshot: snap, UserMessage: "hello recover",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := runs.UpdateStatus(ctx, run.ID, runstatus.Pending, runstatus.Running, "", ""); err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(planner.CheckpointPayload{
		Messages:  []llm.Message{{Role: "assistant", Content: "recovered answer"}},
		Iteration: 1,
	})
	if _, err := runs.SaveCheckpoint(ctx, run.ID, runstore.CheckpointPostLLM, payload); err != nil {
		t.Fatal(err)
	}
	if err := runs.UpdateStatus(ctx, run.ID, runstatus.Running, runstatus.Recovering, "", "stale"); err != nil {
		t.Fatal(err)
	}

	script := &scriptedLLM{steps: []llm.Response{{Content: "should not call llm"}}}
	hub := planner.NewConfirmHub()
	exec := tool.NewExecutor(tool.LogAuditor{}, time.Second)
	cm := planner.NewContextManager(24000, 0.7, nil)
	loop := planner.NewReactLoop(script, exec, cm, hub)
	reg := tool.NewRegistry()
	_ = reg.RegisterBuiltins(map[string]tool.Handler{
		"calculator": builtin.Calculator,
	}, []tool.Definition{tool.BuiltinDefinitions()[0]})
	runner := agentrt.NewRunnerWith(reg, loop, agentrt.RunnerOptions{
		DefaultModel: "mock", AgentTimeout: 5 * time.Second, ConfirmTimeout: time.Second,
	})

	h, err := leases.Acquire(ctx, run.ID, "engine-recovery", 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = leases.Release(ctx, h) }()

	resumer := &Resumer{
		Runs: runs, Leases: leases, Runner: runner,
		ParseDefinition: func(_ []byte) (*agentrt.Definition, error) {
			return &agentrt.Definition{SystemPrompt: "t", Model: "mock", Mode: "single", MaxIterations: 3}, nil
		},
	}
	latest, _ := runs.GetByID(ctx, run.ID)
	if err := resumer.Resume(ctx, latest, h); err != nil {
		t.Fatal(err)
	}

	got, err := runs.GetByID(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != runstatus.Succeeded {
		t.Fatalf("status=%s want SUCCEEDED", got.Status)
	}
	evs, err := runs.ListEventsAfter(ctx, run.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) == 0 {
		t.Fatal("应写入 DONE 事件供客户端续传")
	}
	foundDone := false
	for _, e := range evs {
		if e.EventType == string(planner.EventDone) {
			foundDone = true
			var body map[string]any
			_ = json.Unmarshal(e.Data, &body)
			if body["final_answer"] != "recovered answer" {
				t.Fatalf("final_answer=%v", body["final_answer"])
			}
		}
	}
	if !foundDone {
		t.Fatal("缺少 DONE 事件")
	}
	if script.calls != 0 {
		t.Fatalf("有最终回答检查点时不应再调 LLM, calls=%d", script.calls)
	}
}

func TestScannerWithResumerCompletesStaleRun(t *testing.T) {
	ctx := context.Background()
	runs := runstore.NewMemoryStore()
	leases := lease.NewMemoryManager()

	run, _, err := runs.CreateOrGet(ctx, runstore.CreateParams{
		ID: "run-scan-resume", RequestID: "req-scan", SessionID: "s",
		UserMessage: "ping", DefinitionSnapshot: []byte(`{}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = runs.UpdateStatus(ctx, run.ID, runstatus.Pending, runstatus.Running, "", "")
	payload, _ := json.Marshal(planner.CheckpointPayload{
		Messages: []llm.Message{{Role: "assistant", Content: "from scanner"}}, Iteration: 1,
	})
	_, _ = runs.SaveCheckpoint(ctx, run.ID, runstore.CheckpointPostLLM, payload)

	script := &scriptedLLM{steps: []llm.Response{{Content: "unused"}}}
	hub := planner.NewConfirmHub()
	loop := planner.NewReactLoop(script, tool.NewExecutor(tool.LogAuditor{}, time.Second),
		planner.NewContextManager(24000, 0.7, nil), hub)
	reg := tool.NewRegistry()
	runner := agentrt.NewRunnerWith(reg, loop, agentrt.RunnerOptions{DefaultModel: "mock", AgentTimeout: 5 * time.Second})

	var wg sync.WaitGroup
	s := &Scanner{
		Runs: runs, Leases: leases, OwnerID: "engine-x",
		StaleAge: -time.Hour, LeaseTTL: time.Minute,
		Resumer: &Resumer{
			Runs: runs, Leases: leases, Runner: runner,
			ParseDefinition: func(_ []byte) (*agentrt.Definition, error) {
				return &agentrt.Definition{Model: "mock", Mode: "single", MaxIterations: 2}, nil
			},
		},
	}
	s.scanOnce(ctx, &wg)
	wg.Wait()

	got, _ := runs.GetByID(ctx, run.ID)
	if got.Status != runstatus.Succeeded {
		t.Fatalf("status=%s want SUCCEEDED", got.Status)
	}
}

func TestResumerPersistsConcurrentToolEventsInSequence(t *testing.T) {
	ctx := context.Background()
	runs := runstore.NewMemoryStore()
	leases := lease.NewMemoryManager()
	run, _, err := runs.CreateOrGet(ctx, runstore.CreateParams{
		ID: "run-concurrent", RequestID: "req-concurrent", SessionID: "s-concurrent",
		UserMessage: "run tools", DefinitionSnapshot: []byte(`{}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	const toolCount = 64
	calls := make([]llm.ToolCall, toolCount)
	for i := range calls {
		calls[i] = llm.ToolCall{ID: fmt.Sprintf("c%d", i), Function: llm.FunctionCall{Name: "work", Arguments: `{}`}}
	}
	script := &scriptedLLM{steps: []llm.Response{{ToolCalls: calls}, {Content: "done"}}}
	loop := planner.NewReactLoop(script, tool.NewExecutor(nil, time.Second),
		planner.NewContextManager(24000, 0.7, nil), planner.NewConfirmHub())
	registry := tool.NewRegistry()
	registry.Register(&tool.Tool{
		Def:     tool.Definition{ID: 99, Name: "work", ReadOnly: true},
		Handler: func(context.Context, json.RawMessage) (string, error) { return "ok", nil },
	})
	runner := agentrt.NewRunnerWith(registry, loop, agentrt.RunnerOptions{DefaultModel: "mock", AgentTimeout: 10 * time.Second})
	handle, err := leases.Acquire(ctx, run.ID, "owner", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = leases.Release(ctx, handle) }()
	resumer := &Resumer{
		Runs: runs, Leases: leases, Runner: runner,
		ParseDefinition: func([]byte) (*agentrt.Definition, error) {
			return &agentrt.Definition{ToolIDs: []int64{99}, MaxIterations: 3}, nil
		},
	}
	if err := resumer.Resume(ctx, run, handle); err != nil {
		t.Fatal(err)
	}
	events, err := runs.ListEventsAfter(ctx, run.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != toolCount*2+2 {
		t.Fatalf("persisted %d events, want %d", len(events), toolCount*2+2)
	}
	for i, event := range events {
		if event.EventSeq != int64(i+1) {
			t.Fatalf("event[%d].seq=%d, want %d", i, event.EventSeq, i+1)
		}
	}
	latest, err := runs.GetByID(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if latest.Status != runstatus.Succeeded {
		t.Fatalf("status=%s, want SUCCEEDED", latest.Status)
	}
}

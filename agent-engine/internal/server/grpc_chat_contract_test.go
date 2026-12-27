package server

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"

	"github.com/agent-platform/agent-engine/api/agentpb"
	agentrt "github.com/agent-platform/agent-engine/internal/agent"
	"github.com/agent-platform/agent-engine/internal/lease"
	"github.com/agent-platform/agent-engine/internal/llm"
	"github.com/agent-platform/agent-engine/internal/planner"
	"github.com/agent-platform/agent-engine/internal/runstatus"
	"github.com/agent-platform/agent-engine/internal/runstore"
	"github.com/agent-platform/agent-engine/internal/tool"
	"github.com/agent-platform/agent-engine/internal/tool/builtin"
)

// scriptedLLM 按脚本即时返回，避免 MockClient 流式 sleep 拖慢契约测。
type scriptedLLM struct {
	steps    []llm.Response
	calls    int
	requests []llm.Request
}

func (s *scriptedLLM) Chat(_ context.Context, req llm.Request, onChunk func(llm.StreamChunk)) (*llm.Response, error) {
	s.requests = append(s.requests, req)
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

type chatHarness struct {
	client agentpb.AgentEngineClient
	runs   runstore.Store
	mr     *miniredis.Miniredis
	llm    *scriptedLLM
}

func startChatHarness(t *testing.T) *chatHarness {
	t.Helper()
	return startChatHarnessWithStore(t, runstore.NewMemoryStore())
}

func startChatHarnessWithStore(t *testing.T, runs runstore.Store) *chatHarness {
	t.Helper()
	mr := miniredis.RunT(t)
	leases := lease.NewRedisManagerFromClient(redis.NewClient(&redis.Options{
		Addr:       mr.Addr(),
		MaxRetries: 0, // fail-closed 契约测需快速失败，避免池重试拖慢
	}))

	script := &scriptedLLM{steps: []llm.Response{{
		Content: "契约测试最终回答",
		Usage:   llm.Usage{PromptTokens: 1, CompletionTokens: 1, TotalTokens: 2},
	}}}
	hub := planner.NewConfirmHub()
	exec := tool.NewExecutor(tool.LogAuditor{}, time.Second)
	cm := planner.NewContextManager(24000, 0.7, nil)
	loop := planner.NewReactLoop(script, exec, cm, hub)
	reg := tool.NewRegistry()
	_ = reg.RegisterBuiltins(map[string]tool.Handler{
		"calculator": builtin.Calculator,
	}, []tool.Definition{tool.BuiltinDefinitions()[0]})
	runner := agentrt.NewRunnerWith(reg, loop, agentrt.RunnerOptions{
		DefaultModel:   "test-model",
		AgentTimeout:   5 * time.Second,
		ConfirmTimeout: time.Second,
	})

	lis := bufconn.Listen(1 << 20)
	gs := grpc.NewServer()
	srv := NewEngineServerWith(EngineDeps{
		Runner:     runner,
		Sessions:   agentrt.NewSessionManager(),
		ConfirmHub: hub,
		Runs:       runs,
		Leases:     leases,
		OwnerID:    "engine-contract-test",
		LeaseTTL:   5 * time.Second,
	})
	agentpb.RegisterAgentEngineServer(gs, srv)
	go func() { _ = gs.Serve(lis) }()
	t.Cleanup(func() {
		gs.Stop()
		_ = lis.Close()
	})

	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return lis.DialContext(ctx)
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatalf("dial bufconn: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	return &chatHarness{
		client: agentpb.NewAgentEngineClient(conn),
		runs:   runs,
		mr:     mr,
		llm:    script,
	}
}

func sampleRequest(requestID, runID string, resumeFrom int64) *agentpb.AgentRequest {
	return &agentpb.AgentRequest{
		SessionId:     "sess-contract",
		AgentId:       "1",
		AgentVersion:  1,
		UserMessage:   "你好，契约测试",
		RequestId:     requestID,
		RunId:         runID,
		ResumeFromSeq: resumeFrom,
		Definition: &agentpb.AgentDefinition{
			SystemPrompt:  "you are a test agent",
			Model:         "test-model",
			Temperature:   0,
			Mode:          "single",
			MaxIterations: 3,
		},
	}
}

func recvAll(t *testing.T, stream agentpb.AgentEngine_ChatClient) []*agentpb.AgentEvent {
	t.Helper()
	var out []*agentpb.AgentEvent
	for {
		ev, err := stream.Recv()
		if err == io.EOF {
			return out
		}
		if err != nil {
			t.Fatalf("recv: %v", err)
		}
		out = append(out, ev)
	}
}

func TestChatContractHappyPathEventSeq(t *testing.T) {
	h := startChatHarness(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	stream, err := h.client.Chat(ctx, sampleRequest("req-happy", "run-happy", 0))
	if err != nil {
		t.Fatal(err)
	}
	evs := recvAll(t, stream)
	if len(evs) == 0 {
		t.Fatal("expected events")
	}
	var sawDone bool
	var lastSeq int64
	for _, ev := range evs {
		if ev.GetEventSeq() > 0 {
			if ev.GetEventSeq() <= lastSeq {
				t.Fatalf("event_seq not increasing: prev=%d got=%d type=%v", lastSeq, ev.GetEventSeq(), ev.GetType())
			}
			lastSeq = ev.GetEventSeq()
		}
		if ev.GetType() == agentpb.AgentEvent_DONE {
			sawDone = true
			if ev.GetRunId() == "" {
				t.Fatal("DONE missing run_id")
			}
		}
	}
	if !sawDone {
		t.Fatalf("want DONE, events=%v", summarizeTypes(evs))
	}
	if h.llm.calls != 1 {
		t.Fatalf("llm calls=%d want 1", h.llm.calls)
	}
}

func TestChatContractRequestIDIdempotentReplay(t *testing.T) {
	h := startChatHarness(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	stream1, err := h.client.Chat(ctx, sampleRequest("req-idem", "run-idem-a", 0))
	if err != nil {
		t.Fatal(err)
	}
	first := recvAll(t, stream1)
	if !hasType(first, agentpb.AgentEvent_DONE) {
		t.Fatalf("first pass want DONE, got %v", summarizeTypes(first))
	}
	callsAfterFirst := h.llm.calls

	// 相同 request_id、不同候选 run_id：应复用终态并重放，不再次执行 ReAct。
	stream2, err := h.client.Chat(ctx, sampleRequest("req-idem", "run-idem-b", 0))
	if err != nil {
		t.Fatal(err)
	}
	second := recvAll(t, stream2)
	if !hasType(second, agentpb.AgentEvent_DONE) {
		t.Fatalf("replay want DONE, got %v", summarizeTypes(second))
	}
	if h.llm.calls != callsAfterFirst {
		t.Fatalf("idempotent replay must not re-run LLM: calls %d -> %d", callsAfterFirst, h.llm.calls)
	}
	if first[0].GetRunId() != second[0].GetRunId() {
		t.Fatalf("run_id mismatch on replay: %s vs %s", first[0].GetRunId(), second[0].GetRunId())
	}
}

func TestChatContractResumeFromSeq(t *testing.T) {
	h := startChatHarness(t)
	ctx := context.Background()

	run, _, err := h.runs.CreateOrGet(ctx, runstore.CreateParams{
		ID: "run-resume", RequestID: "req-resume", SessionID: "sess-contract", AgentID: "1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.runs.UpdateStatus(ctx, run.ID, runstatus.Pending, runstatus.Running, "", ""); err != nil {
		t.Fatal(err)
	}
	for i := int64(1); i <= 3; i++ {
		payload, _ := json.Marshal(map[string]any{"n": i})
		if err := h.runs.AppendEvent(ctx, runstore.Event{
			RunID: run.ID, EventSeq: i, EventType: string(planner.EventToken),
			Data: payload, RunStatus: runstatus.Running,
		}); err != nil {
			t.Fatal(err)
		}
	}
	donePayload, _ := json.Marshal(map[string]any{"final_answer": "replayed"})
	if err := h.runs.AppendEvent(ctx, runstore.Event{
		RunID: run.ID, EventSeq: 4, EventType: string(planner.EventDone),
		Data: donePayload, RunStatus: runstatus.Succeeded,
	}); err != nil {
		t.Fatal(err)
	}
	// AppendEvent 已将 status 置为 SUCCEEDED，供终态重放路径使用。

	stream, err := h.client.Chat(ctx, sampleRequest("req-resume", "ignored", 2))
	if err != nil {
		t.Fatal(err)
	}
	evs := recvAll(t, stream)
	if len(evs) != 2 {
		t.Fatalf("want 2 events after seq=2, got %d (%v)", len(evs), summarizeTypes(evs))
	}
	if evs[0].GetEventSeq() != 3 || evs[1].GetEventSeq() != 4 {
		t.Fatalf("unexpected seqs: %d, %d", evs[0].GetEventSeq(), evs[1].GetEventSeq())
	}
	if h.llm.calls != 0 {
		t.Fatalf("terminal resume must not call LLM, calls=%d", h.llm.calls)
	}
}

func TestChatContractRedisFailClosed(t *testing.T) {
	h := startChatHarness(t)
	h.mr.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	stream, err := h.client.Chat(ctx, sampleRequest("req-redis-down", "run-redis-down", 0))
	if err != nil {
		t.Fatal(err)
	}
	evs := recvAll(t, stream)
	if len(evs) != 1 || evs[0].GetType() != agentpb.AgentEvent_ERROR {
		t.Fatalf("want single ERROR, got %v", summarizeTypes(evs))
	}
	var payload map[string]string
	if err := json.Unmarshal([]byte(evs[0].GetData()), &payload); err != nil {
		t.Fatal(err)
	}
	if payload["code"] != "LEASE_UNAVAILABLE" {
		t.Fatalf("want LEASE_UNAVAILABLE, got %+v", payload)
	}
	if !strings.Contains(payload["message"], "fail-closed") {
		t.Fatalf("message should mention fail-closed: %s", payload["message"])
	}
	if h.llm.calls != 0 {
		t.Fatalf("fail-closed must not execute ReAct, calls=%d", h.llm.calls)
	}
}

func hasType(evs []*agentpb.AgentEvent, want agentpb.AgentEvent_EventType) bool {
	for _, ev := range evs {
		if ev.GetType() == want {
			return true
		}
	}
	return false
}

func summarizeTypes(evs []*agentpb.AgentEvent) []string {
	out := make([]string, 0, len(evs))
	for _, ev := range evs {
		out = append(out, ev.GetType().String())
	}
	return out
}

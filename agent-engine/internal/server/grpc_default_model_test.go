package server

import (
	"context"
	"testing"
	"time"

	"github.com/agent-platform/agent-engine/api/agentpb"
	agentrt "github.com/agent-platform/agent-engine/internal/agent"
	"github.com/agent-platform/agent-engine/internal/lease"
	"github.com/agent-platform/agent-engine/internal/llm"
	"github.com/agent-platform/agent-engine/internal/planner"
	"github.com/agent-platform/agent-engine/internal/ratelimit"
	"github.com/agent-platform/agent-engine/internal/runstore"
	"github.com/agent-platform/agent-engine/internal/tool"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/encoding/protojson"
)

type blankModelStream struct {
	grpc.ServerStream
	events []*agentpb.AgentEvent
}

func (s *blankModelStream) Context() context.Context { return context.Background() }
func (s *blankModelStream) Send(e *agentpb.AgentEvent) error {
	s.events = append(s.events, e)
	return nil
}

type blankModelLLM struct{ requests []llm.Request }

func (c *blankModelLLM) Chat(_ context.Context, r llm.Request, _ func(llm.StreamChunk)) (*llm.Response, error) {
	c.requests = append(c.requests, r)
	return &llm.Response{Content: "ok"}, nil
}
func TestAcceptanceBlankDefinitionCannotBypassDefaultModelQuota(t *testing.T) {
	ctx := context.Background()
	limiter := ratelimit.NewMemoryLimiter(ratelimit.Config{Model: 1, Window: time.Hour})
	if err := limiter.Allow(ctx, ratelimit.Key{Model: "expensive-default"}); err != nil {
		t.Fatal(err)
	}
	client := &blankModelLLM{}
	hub := planner.NewConfirmHub()
	loop := planner.NewReactLoop(client, tool.NewExecutor(nil, time.Second), planner.NewContextManager(24000, .7, nil), hub)
	runner := agentrt.NewRunnerWith(tool.NewRegistry(), loop, agentrt.RunnerOptions{DefaultModel: "expensive-default", AgentTimeout: time.Second})
	srv := NewEngineServerWith(EngineDeps{Runner: runner, Sessions: agentrt.NewSessionManager(), ConfirmHub: hub, Runs: runstore.NewMemoryStore(), Leases: lease.NewMemoryManager(), Limiter: limiter})
	req := sampleRequest("blank-model-quota", "blank-model-quota", 0)
	req.Definition.Model = ""
	stream := &blankModelStream{}
	if err := srv.Chat(req, stream); err != nil {
		t.Fatal(err)
	}
	if len(client.requests) > 0 {
		t.Fatalf("blank-model quota admitted LLM model=%q although its one-request quota was exhausted; calls=%d events=%v", client.requests[0].Model, len(client.requests), summarizeTypes(stream.events))
	}
	assertAdmissionError(t, &acceptanceStream{events: stream.events}, "RATE_LIMITED")
}

func defaultModelServer(runs runstore.Store, model string, limiter ratelimit.Limiter, client *blankModelLLM) *EngineServer {
	hub := planner.NewConfirmHub()
	loop := planner.NewReactLoop(client, tool.NewExecutor(nil, time.Second), planner.NewContextManager(24000, .7, nil), hub)
	runner := agentrt.NewRunnerWith(tool.NewRegistry(), loop, agentrt.RunnerOptions{DefaultModel: model, AgentTimeout: time.Second})
	return NewEngineServerWith(EngineDeps{Runner: runner, Sessions: agentrt.NewSessionManager(), ConfirmHub: hub,
		Runs: runs, Leases: lease.NewMemoryManager(), Limiter: limiter})
}

func TestChatFreezesResolvedDefaultModelWithoutMutatingRequest(t *testing.T) {
	store := &interruptedClaimStore{OwnedStore: runstore.NewMemoryStore()}
	req := sampleRequest("frozen-default", "frozen-default", 0)
	req.Definition.Model = ""
	client := &blankModelLLM{}
	first := defaultModelServer(store, "original-default", nil, client)
	if err := first.Chat(req, &blankModelStream{}); err != nil {
		t.Fatal(err)
	}
	run, err := store.GetByRequestID(context.Background(), req.RequestId)
	if err != nil {
		t.Fatal(err)
	}
	frozen, err := DefinitionFromSnapshot(run.DefinitionSnapshot)
	if err != nil || frozen.Model != "original-default" {
		t.Fatalf("effective model not frozen: definition=%+v err=%v", frozen, err)
	}
	if req.Definition.Model != "" || len(client.requests) != 0 {
		t.Fatalf("request mutated or interrupted execution ran: model=%q calls=%d", req.Definition.Model, len(client.requests))
	}
	retry := defaultModelServer(store, "replacement-default", nil, client)
	stream := &blankModelStream{}
	if err := retry.Chat(req, stream); err != nil {
		t.Fatal(err)
	}
	if len(client.requests) != 1 || client.requests[0].Model != "original-default" || !hasType(stream.events, agentpb.AgentEvent_DONE) {
		t.Fatalf("default model changed across retry: requests=%+v events=%v", client.requests, summarizeTypes(stream.events))
	}
}

func TestChatLegacyBlankSnapshotUsesEffectiveDefaultQuota(t *testing.T) {
	ctx := context.Background()
	store := runstore.NewMemoryStore()
	req := sampleRequest("legacy-blank-default", "legacy-blank-default", 0)
	req.Definition.Model = ""
	snapshot, err := protojson.Marshal(req.Definition)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.CreateOrGet(ctx, runstore.CreateParams{ID: req.RunId, RequestID: req.RequestId,
		SessionID: req.SessionId, AgentID: req.AgentId, DefinitionSnapshot: snapshot, UserMessage: req.UserMessage}); err != nil {
		t.Fatal(err)
	}
	limiter := ratelimit.NewMemoryLimiter(ratelimit.Config{Model: 1, Window: time.Hour})
	if err := limiter.Allow(ctx, ratelimit.Key{Model: "current-default"}); err != nil {
		t.Fatal(err)
	}
	client := &blankModelLLM{}
	stream := &blankModelStream{}
	if err := defaultModelServer(store, "current-default", limiter, client).Chat(req, stream); err != nil {
		t.Fatal(err)
	}
	if len(client.requests) != 0 {
		t.Fatalf("legacy blank snapshot bypassed default quota: requests=%+v", client.requests)
	}
	assertAdmissionError(t, &acceptanceStream{events: stream.events}, "RATE_LIMITED")
}

package server

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/agent-platform/agent-engine/api/agentpb"
	agentrt "github.com/agent-platform/agent-engine/internal/agent"
	"github.com/agent-platform/agent-engine/internal/lease"
	"github.com/agent-platform/agent-engine/internal/llm"
	"github.com/agent-platform/agent-engine/internal/planner"
	"github.com/agent-platform/agent-engine/internal/ratelimit"
	"github.com/agent-platform/agent-engine/internal/runstatus"
	"github.com/agent-platform/agent-engine/internal/runstore"
	"github.com/agent-platform/agent-engine/internal/tool"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/encoding/protojson"
)

type acceptanceStream struct {
	grpc.ServerStream
	events []*agentpb.AgentEvent
}

func (s *acceptanceStream) Context() context.Context { return context.Background() }
func (s *acceptanceStream) Send(e *agentpb.AgentEvent) error {
	s.events = append(s.events, e)
	return nil
}

type acceptanceQuotaLLM struct {
	calls    int
	requests []llm.Request
}

func (c *acceptanceQuotaLLM) Chat(_ context.Context, req llm.Request, _ func(llm.StreamChunk)) (*llm.Response, error) {
	c.calls++
	c.requests = append(c.requests, req)
	return &llm.Response{Content: "answer"}, nil
}

func TestAcceptanceRetryCannotBypassPersistedModelLimit(t *testing.T) {
	ctx := context.Background()
	runs := runstore.NewMemoryStore()
	limiter := ratelimit.NewMemoryLimiter(ratelimit.Config{Model: 1, Window: time.Hour})
	if err := limiter.Allow(ctx, ratelimit.Key{Model: "expensive-model"}); err != nil {
		t.Fatal(err)
	}
	req := sampleRequest("retry-limit", "retry-limit", 0)
	req.Definition.Model = "expensive-model"
	snapshot, err := protojson.Marshal(req.Definition)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = runs.CreateOrGet(ctx, runstore.CreateParams{ID: req.RunId, RequestID: req.RequestId,
		SessionID: req.SessionId, AgentID: req.AgentId, DefinitionSnapshot: snapshot, UserMessage: req.UserMessage})
	if err != nil {
		t.Fatal(err)
	}
	req.Definition.Model = "unused-model"
	client := &acceptanceQuotaLLM{}
	hub := planner.NewConfirmHub()
	loop := planner.NewReactLoop(client, tool.NewExecutor(nil, time.Second), planner.NewContextManager(24000, .7, nil), hub)
	runner := agentrt.NewRunnerWith(tool.NewRegistry(), loop, agentrt.RunnerOptions{AgentTimeout: time.Second})
	srv := NewEngineServerWith(EngineDeps{Runner: runner, Sessions: agentrt.NewSessionManager(), ConfirmHub: hub,
		Runs: runs, Leases: lease.NewMemoryManager(), Limiter: limiter})
	stream := &acceptanceStream{}
	if err := srv.Chat(req, stream); err != nil {
		t.Fatal(err)
	}
	if client.calls != 0 && client.requests[0].Model == "expensive-model" {
		t.Fatalf("exhausted model quota bypassed: limiter admitted request model %q, but executed persisted model %q (%d LLM calls, events=%v)",
			req.Definition.Model, client.requests[0].Model, client.calls, summarizeTypes(stream.events))
	}
	assertAdmissionError(t, stream, "RATE_LIMITED")
	run, err := runs.GetByID(ctx, req.RunId)
	if err != nil || run.Status != runstatus.Pending || run.FencingToken != 0 {
		t.Fatalf("rate limited run was mutated: run=%+v err=%v", run, err)
	}
}

type admissionRaceStore struct {
	runstore.OwnedStore
	lookupError error
	hideWinner  bool
	claims      int
}

func (s *admissionRaceStore) GetByRequestID(ctx context.Context, id string) (*runstore.Run, error) {
	if s.lookupError != nil {
		return nil, s.lookupError
	}
	if s.hideWinner {
		s.hideWinner = false
		return nil, runstore.ErrNotFound
	}
	return s.OwnedStore.GetByRequestID(ctx, id)
}

func (s *admissionRaceStore) ClaimOwnership(ctx context.Context, owner runstore.Ownership) (*runstore.Run, error) {
	s.claims++
	return s.OwnedStore.ClaimOwnership(ctx, owner)
}

func assertAdmissionError(t *testing.T, stream *acceptanceStream, code string) {
	t.Helper()
	if len(stream.events) != 1 || stream.events[0].Type != agentpb.AgentEvent_ERROR {
		t.Fatalf("want one %s error, got %v", code, summarizeTypes(stream.events))
	}
	var payload map[string]string
	if err := json.Unmarshal([]byte(stream.events[0].Data), &payload); err != nil || payload["code"] != code {
		t.Fatalf("want %s, payload=%v err=%v", code, payload, err)
	}
}

func TestChatAdmissionRejectsModelChangedByConcurrentRequestWinner(t *testing.T) {
	runs := runstore.NewMemoryStore()
	req := sampleRequest("admission-race", "admission-race", 0)
	req.Definition.Model = "winning-model"
	snapshot, err := protojson.Marshal(req.Definition)
	if err != nil {
		t.Fatal(err)
	}
	before, _, err := runs.CreateOrGet(context.Background(), runstore.CreateParams{ID: req.RunId, RequestID: req.RequestId, SessionID: req.SessionId, AgentID: req.AgentId, DefinitionSnapshot: snapshot, UserMessage: req.UserMessage})
	if err != nil {
		t.Fatal(err)
	}
	req.Definition.Model = "admitted-model"
	store := &admissionRaceStore{OwnedStore: runs, hideWinner: true}
	client := &acceptanceQuotaLLM{}
	hub := planner.NewConfirmHub()
	loop := planner.NewReactLoop(client, tool.NewExecutor(nil, time.Second), planner.NewContextManager(24000, .7, nil), hub)
	runner := agentrt.NewRunnerWith(tool.NewRegistry(), loop, agentrt.RunnerOptions{AgentTimeout: time.Second})
	srv := NewEngineServerWith(EngineDeps{Runner: runner, Sessions: agentrt.NewSessionManager(), ConfirmHub: hub, Runs: store, Leases: lease.NewMemoryManager()})
	stream := &acceptanceStream{}
	if err := srv.Chat(req, stream); err != nil {
		t.Fatal(err)
	}
	assertAdmissionError(t, stream, "REQUEST_CONFLICT")
	after, err := runs.GetByID(context.Background(), req.RunId)
	if err != nil || !reflect.DeepEqual(before, after) || client.calls != 0 || store.claims != 0 {
		t.Fatalf("concurrent winner executed or mutated: before=%+v after=%+v calls=%d claims=%d err=%v", before, after, client.calls, store.claims, err)
	}
}

func TestChatAdmissionFailsClosedWhenRequestLookupFails(t *testing.T) {
	store := &admissionRaceStore{OwnedStore: runstore.NewMemoryStore(), lookupError: errors.New("database unavailable")}
	srv := NewEngineServerWith(EngineDeps{Runs: store, Leases: lease.NewMemoryManager()})
	stream := &acceptanceStream{}
	if err := srv.Chat(sampleRequest("lookup-failure", "lookup-failure", 0), stream); err != nil {
		t.Fatal(err)
	}
	assertAdmissionError(t, stream, "STORE_UNAVAILABLE")
	if store.claims != 0 {
		t.Fatalf("claimed ownership after failed admission lookup %d times", store.claims)
	}
	if _, err := store.OwnedStore.GetByRequestID(context.Background(), "lookup-failure"); !errors.Is(err, runstore.ErrNotFound) {
		t.Fatalf("created run after lookup failure: %v", err)
	}
}

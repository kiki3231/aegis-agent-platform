package server

import (
	"context"
	"github.com/agent-platform/agent-engine/api/agentpb"
	agentrt "github.com/agent-platform/agent-engine/internal/agent"
	"github.com/agent-platform/agent-engine/internal/lease"
	"github.com/agent-platform/agent-engine/internal/llm"
	"github.com/agent-platform/agent-engine/internal/planner"
	"github.com/agent-platform/agent-engine/internal/ratelimit"
	"github.com/agent-platform/agent-engine/internal/runstore"
	"github.com/agent-platform/agent-engine/internal/tool"
	"google.golang.org/grpc"
	"testing"
	"time"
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
}

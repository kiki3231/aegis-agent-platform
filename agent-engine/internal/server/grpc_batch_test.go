package server

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"
	"net"

	"github.com/agent-platform/agent-engine/api/agentpb"
	agentrt "github.com/agent-platform/agent-engine/internal/agent"
	"github.com/agent-platform/agent-engine/internal/lease"
	"github.com/agent-platform/agent-engine/internal/llm"
	"github.com/agent-platform/agent-engine/internal/planner"
	"github.com/agent-platform/agent-engine/internal/runstore"
	"github.com/agent-platform/agent-engine/internal/tool"
)

type countingBatchStore struct {
	runstore.OwnedStore
	batchCalls atomic.Int64
	eventCount atomic.Int64
}

func (c *countingBatchStore) AppendEventsBatch(ctx context.Context, events []runstore.Event) error {
	c.batchCalls.Add(1)
	c.eventCount.Add(int64(len(events)))
	return c.OwnedStore.AppendEventsBatch(ctx, events)
}

type manyTokenLLM struct {
	tokens int
}

func (m *manyTokenLLM) Chat(_ context.Context, _ llm.Request, onChunk func(llm.StreamChunk)) (*llm.Response, error) {
	for i := 0; i < m.tokens; i++ {
		onChunk(llm.StreamChunk{ContentDelta: "a"})
	}
	return &llm.Response{Content: "done"}, nil
}

func TestChatTokenBatchingReducesWriteTx(t *testing.T) {
	mr := miniredis.RunT(t)
	leases := lease.NewRedisManagerFromClient(redis.NewClient(&redis.Options{Addr: mr.Addr()}))
	store := &countingBatchStore{OwnedStore: runstore.NewMemoryStore()}

	hub := planner.NewConfirmHub()
	exec := tool.NewExecutor(tool.LogAuditor{}, time.Second)
	loop := planner.NewReactLoop(&manyTokenLLM{tokens: 30}, exec, planner.NewContextManager(24000, 0.7, nil), hub)
	runner := agentrt.NewRunnerWith(tool.NewRegistry(), loop, agentrt.RunnerOptions{
		DefaultModel: "m", AgentTimeout: 5 * time.Second,
	})

	lis := bufconn.Listen(1 << 20)
	gs := grpc.NewServer()
	agentpb.RegisterAgentEngineServer(gs, NewEngineServerWith(EngineDeps{
		Runner: runner, Sessions: agentrt.NewSessionManager(), ConfirmHub: hub,
		Runs: store, Leases: leases, OwnerID: "eng-batch", LeaseTTL: 5 * time.Second,
	}))
	go func() { _ = gs.Serve(lis) }()
	t.Cleanup(func() { gs.Stop(); _ = lis.Close() })

	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	stream, err := agentpb.NewAgentEngineClient(conn).Chat(context.Background(), sampleRequest("req-batch", "run-batch", 0))
	if err != nil {
		t.Fatal(err)
	}
	evs := recvAll(t, stream)
	// 30 TOKEN + 1 DONE = 31 events
	if len(evs) != 31 {
		t.Fatalf("expected 31 events, got %d", len(evs))
	}
	for i, ev := range evs {
		if ev.GetEventSeq() != int64(i+1) {
			t.Fatalf("seq mismatch at %d: got %d", i, ev.GetEventSeq())
		}
	}
	if got := store.batchCalls.Load(); got > 2 {
		t.Fatalf("expected <=2 batched DB transactions for 30 tokens + DONE, got %d", got)
	}
	t.Logf("31 events persisted in %d DB batch tx (%.1fx reduction)", store.batchCalls.Load(), 31.0/float64(store.batchCalls.Load()))
}

package server

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/agent-platform/agent-engine/api/agentpb"
	"github.com/agent-platform/agent-engine/internal/lease"
	"github.com/agent-platform/agent-engine/internal/runstatus"
	"github.com/agent-platform/agent-engine/internal/runstore"
	"github.com/redis/go-redis/v9"
)

type takeoverCheckpointStore struct {
	runstore.OwnedStore
	takeover func(context.Context, runstore.Ownership) error
	called   bool
}

func (s *takeoverCheckpointStore) SaveCheckpointOwned(ctx context.Context, owner runstore.Ownership, kind string, payload []byte) (runstore.Checkpoint, error) {
	if !s.called {
		s.called = true
		if err := s.takeover(ctx, owner); err != nil {
			return runstore.Checkpoint{}, err
		}
	}
	return s.OwnedStore.SaveCheckpointOwned(ctx, owner, kind, payload)
}

func TestChatTakeoverAfterAssertRejectsOldCheckpointAndFailure(t *testing.T) {
	mem := runstore.NewMemoryStore()
	s := &takeoverCheckpointStore{OwnedStore: mem}
	h := startChatHarnessWithStore(t, s)
	var bootstrap *runstore.Checkpoint
	s.takeover = func(ctx context.Context, old runstore.Ownership) error {
		// SaveCheckpointOwned is called after the old Redis Assert succeeded.
		var err error
		bootstrap, err = mem.LatestCheckpoint(ctx, old.RunID)
		if err != nil {
			return err
		}
		h.mr.FastForward(time.Minute)
		client := redis.NewClient(&redis.Options{Addr: h.mr.Addr()})
		t.Cleanup(func() { _ = client.Close() })
		next := lease.NewRedisManagerFromClient(client)
		handle, err := next.Acquire(ctx, old.RunID, "successor", time.Minute)
		if err != nil {
			return err
		}
		_, err = mem.ClaimOwnership(ctx, runstore.Ownership{RunID: old.RunID, Token: handle.Token})
		return err
	}
	stream, err := h.client.Chat(context.Background(), sampleRequest("ownership-gap", "ownership-gap", 0))
	if err != nil {
		t.Fatal(err)
	}
	events := recvAll(t, stream)
	if h.llm.calls != 0 {
		t.Fatalf("fenced pre-checkpoint still called LLM %d times", h.llm.calls)
	}
	if !s.called {
		t.Fatal("checkpoint adapter was not exercised")
	}
	if len(events) != 1 || events[0].GetType() != agentpb.AgentEvent_ERROR {
		t.Fatalf("events=%v", summarizeTypes(events))
	}
	var payload map[string]string
	if err := json.Unmarshal([]byte(events[0].Data), &payload); err != nil || payload["code"] != "FENCED" {
		t.Fatalf("payload=%v err=%v", payload, err)
	}
	run, err := mem.GetByID(context.Background(), "ownership-gap")
	if err != nil || run.Status != runstatus.Running || run.FencingToken != 2 || run.LastEventSeq != 0 {
		t.Fatalf("successor mutated: run=%+v err=%v", run, err)
	}
	checkpoint, err := mem.LatestCheckpoint(context.Background(), run.ID)
	if err != nil || bootstrap == nil || bootstrap.CheckpointSeq != 1 || bootstrap.Kind != runstore.CheckpointPreLLM || !reflect.DeepEqual(bootstrap, checkpoint) {
		t.Fatalf("stale owner changed bootstrap checkpoint: before=%+v after=%+v err=%v", bootstrap, checkpoint, err)
	}
}

type legacyOnlyStore struct{ runstore.Store }

func TestChatRejectsStoreWithoutDurableOwnership(t *testing.T) {
	h := startChatHarnessWithStore(t, &legacyOnlyStore{Store: runstore.NewMemoryStore()})
	stream, err := h.client.Chat(context.Background(), sampleRequest("legacy-store", "legacy-store", 0))
	if err != nil {
		t.Fatal(err)
	}
	events := recvAll(t, stream)
	if len(events) != 1 || events[0].GetType() != agentpb.AgentEvent_ERROR || h.llm.calls != 0 {
		t.Fatalf("events=%v calls=%d", summarizeTypes(events), h.llm.calls)
	}
	var payload map[string]string
	if err := json.Unmarshal([]byte(events[0].Data), &payload); err != nil || payload["code"] != "STORE_UNAVAILABLE" {
		t.Fatalf("payload=%v err=%v", payload, err)
	}
}

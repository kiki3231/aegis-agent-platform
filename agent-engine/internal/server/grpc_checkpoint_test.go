package server

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/agent-platform/agent-engine/api/agentpb"
	"github.com/agent-platform/agent-engine/internal/runstore"
	"google.golang.org/protobuf/encoding/protojson"
)

type checkpointReadStore struct {
	runstore.OwnedStore
	checkpoint *runstore.Checkpoint
	err        error
}

func (s *checkpointReadStore) LatestCheckpoint(context.Context, string) (*runstore.Checkpoint, error) {
	return s.checkpoint, s.err
}

func TestChatRetryFailsClosedWhenCheckpointCannotBeLoaded(t *testing.T) {
	for _, test := range []struct {
		name       string
		checkpoint *runstore.Checkpoint
		err        error
		code       string
	}{
		{"read failure", nil, errors.New("checkpoint database unavailable"), "CHECKPOINT_READ_FAILED"},
		{"corrupt payload", &runstore.Checkpoint{Kind: runstore.CheckpointPreTool, Payload: []byte(`{broken`)}, nil, "CHECKPOINT_INVALID"},
		{"incomplete valid JSON", &runstore.Checkpoint{Kind: runstore.CheckpointPreLLM, Payload: []byte(`{}`)}, nil, "CHECKPOINT_INVALID"},
		{"unknown kind", &runstore.Checkpoint{Kind: "future_checkpoint", Payload: []byte(`{"messages":[],"iteration":1}`)}, nil, "CHECKPOINT_INVALID"},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := &checkpointReadStore{OwnedStore: runstore.NewMemoryStore(), checkpoint: test.checkpoint, err: test.err}
			h := startChatHarnessWithStore(t, store)
			req := sampleRequest("checkpoint-request", "checkpoint-run", 0)
			snapshot, err := protojson.Marshal(req.Definition)
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err = store.CreateOrGet(context.Background(), runstore.CreateParams{ID: req.RunId, RequestID: req.RequestId, SessionID: req.SessionId, AgentID: req.AgentId, DefinitionSnapshot: snapshot}); err != nil {
				t.Fatal(err)
			}
			stream, err := h.client.Chat(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			events := recvAll(t, stream)
			if h.llm.calls != 0 {
				t.Fatalf("checkpoint failure restarted execution with %d LLM calls", h.llm.calls)
			}
			if len(events) != 1 || events[0].Type != agentpb.AgentEvent_ERROR {
				t.Fatalf("events=%v", summarizeTypes(events))
			}
			var payload map[string]string
			if err = json.Unmarshal([]byte(events[0].Data), &payload); err != nil || payload["code"] != test.code {
				t.Fatalf("payload=%v err=%v", payload, err)
			}
		})
	}
}

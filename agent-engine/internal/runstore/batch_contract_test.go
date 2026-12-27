package runstore

import (
	"context"
	"testing"

	"github.com/agent-platform/agent-engine/internal/runstatus"
)

func TestAppendBatchRejectsMixedRunsWithoutMutation(t *testing.T) {
	s := NewMemoryStore()
	ctx := context.Background()
	for _, id := range []string{"first", "second"} {
		if _, _, err := s.CreateOrGet(ctx, CreateParams{ID: id, RequestID: id}); err != nil {
			t.Fatal(err)
		}
	}
	err := s.AppendEventsBatch(ctx, []Event{
		{RunID: "first", EventSeq: 1, EventType: "token", Data: []byte(`{}`)},
		{RunID: "second", EventSeq: 2, EventType: "done", Data: []byte(`{}`)},
	})
	if err == nil {
		t.Fatal("mixed run batch must fail")
	}
	for _, id := range []string{"first", "second"} {
		events, err := s.ListEventsAfter(ctx, id, 0)
		if err != nil || len(events) != 0 {
			t.Fatalf("invalid batch changed %s: events=%v err=%v", id, events, err)
		}
	}
}

func TestAppendBatchRejectsMixedOwnersWithoutMutation(t *testing.T) {
	s := NewMemoryStore()
	ctx := context.Background()
	if _, _, err := s.CreateOrGet(ctx, CreateParams{ID: "run", RequestID: "request"}); err != nil {
		t.Fatal(err)
	}
	err := s.AppendEventsBatch(ctx, []Event{
		{RunID: "run", EventSeq: 1, EventType: "token", FencingToken: 2},
		{RunID: "run", EventSeq: 2, EventType: "done", FencingToken: 1},
	})
	if err == nil {
		t.Fatal("a newer token must not authorize another owner's event")
	}
	run, _ := s.GetByID(ctx, "run")
	if run.LastEventSeq != 0 || run.FencingToken != 0 {
		t.Fatalf("invalid batch changed run: %+v", run)
	}
}

func TestMemoryEventDataIsOwnedByStore(t *testing.T) {
	s := NewMemoryStore()
	ctx := context.Background()
	if _, _, err := s.CreateOrGet(ctx, CreateParams{ID: "run", RequestID: "request"}); err != nil {
		t.Fatal(err)
	}
	payload := []byte(`{"value":1}`)
	if err := s.AppendEvent(ctx, Event{RunID: "run", EventSeq: 1, EventType: "token", Data: payload, RunStatus: runstatus.Running}); err != nil {
		t.Fatal(err)
	}
	payload[9] = '2'
	first, _ := s.ListEventsAfter(ctx, "run", 0)
	if string(first[0].Data) != `{"value":1}` {
		t.Fatalf("caller changed persisted event: %s", first[0].Data)
	}
	first[0].Data[9] = '3'
	second, _ := s.ListEventsAfter(ctx, "run", 0)
	if string(second[0].Data) != `{"value":1}` {
		t.Fatalf("reader changed persisted event: %s", second[0].Data)
	}
}

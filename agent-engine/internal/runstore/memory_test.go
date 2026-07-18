package runstore

import (
	"context"
	"testing"

	"github.com/agent-platform/agent-engine/internal/runstatus"
)

func TestCreateOrGetIdempotent(t *testing.T) {
	s := NewMemoryStore()
	ctx := context.Background()
	p := CreateParams{
		ID:          "run-1",
		RequestID:   "req-abc",
		SessionID:   "sess-1",
		AgentID:     "42",
		UserMessage: "hi",
	}
	r1, created1, err := s.CreateOrGet(ctx, p)
	if err != nil || !created1 {
		t.Fatalf("first create: created=%v err=%v", created1, err)
	}
	p2 := p
	p2.ID = "run-2" // 不同 run id，相同 request_id 必须复用第一条
	r2, created2, err := s.CreateOrGet(ctx, p2)
	if err != nil {
		t.Fatal(err)
	}
	if created2 {
		t.Fatal("expected reuse, not create")
	}
	if r1.ID != r2.ID || r2.ID != "run-1" {
		t.Fatalf("idempotent run id mismatch: %s vs %s", r1.ID, r2.ID)
	}
}

func TestCreateOrGetRequiresRequestID(t *testing.T) {
	s := NewMemoryStore()
	_, _, err := s.CreateOrGet(context.Background(), CreateParams{ID: "r1"})
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestAppendEventIdempotentSeq(t *testing.T) {
	s := NewMemoryStore()
	ctx := context.Background()
	r, _, err := s.CreateOrGet(ctx, CreateParams{ID: "run-1", RequestID: "req-1", SessionID: "s"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateStatus(ctx, r.ID, runstatus.Pending, runstatus.Running, "", ""); err != nil {
		t.Fatal(err)
	}
	e := Event{RunID: r.ID, EventSeq: 1, EventType: "token", Data: []byte(`{"content":"a"}`), RunStatus: runstatus.Running}
	if err := s.AppendEvent(ctx, e); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(ctx, e); err != nil {
		t.Fatal(err)
	}
	evs, err := s.ListEventsAfter(ctx, r.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 1 {
		t.Fatalf("want 1 event, got %d", len(evs))
	}
	got, _ := s.GetByID(ctx, r.ID)
	if got.LastEventSeq != 1 {
		t.Fatalf("last_event_seq=%d", got.LastEventSeq)
	}
}

func TestListEventsAfter(t *testing.T) {
	s := NewMemoryStore()
	ctx := context.Background()
	r, _, _ := s.CreateOrGet(ctx, CreateParams{ID: "run-1", RequestID: "req-1", SessionID: "s"})
	_ = s.UpdateStatus(ctx, r.ID, runstatus.Pending, runstatus.Running, "", "")
	for i := int64(1); i <= 5; i++ {
		_ = s.AppendEvent(ctx, Event{RunID: r.ID, EventSeq: i, EventType: "token", Data: []byte(`{}`)})
	}
	evs, err := s.ListEventsAfter(ctx, r.ID, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 2 || evs[0].EventSeq != 4 || evs[1].EventSeq != 5 {
		t.Fatalf("unexpected: %+v", evs)
	}
}

func TestHashDefinitionStable(t *testing.T) {
	a := MustJSON(map[string]any{"model": "m", "temperature": 0.7})
	b := MustJSON(map[string]any{"model": "m", "temperature": 0.7})
	if HashDefinition(a) != HashDefinition(b) {
		t.Fatal("hash not stable")
	}
	c := MustJSON(map[string]any{"model": "other"})
	if HashDefinition(a) == HashDefinition(c) {
		t.Fatal("expected different hash")
	}
}

func TestSaveAndLatestCheckpoint(t *testing.T) {
	s := NewMemoryStore()
	ctx := context.Background()
	r, _, err := s.CreateOrGet(ctx, CreateParams{ID: "run-1", RequestID: "req-1", SessionID: "s"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.LatestCheckpoint(ctx, r.ID); err != ErrNotFound {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	cp1, err := s.SaveCheckpoint(ctx, r.ID, CheckpointPreLLM, []byte(`{"iteration":1}`))
	if err != nil {
		t.Fatal(err)
	}
	if cp1.CheckpointSeq != 1 {
		t.Fatalf("seq=%d", cp1.CheckpointSeq)
	}
	cp2, err := s.SaveCheckpoint(ctx, r.ID, CheckpointPostLLM, []byte(`{"iteration":1,"done":true}`))
	if err != nil {
		t.Fatal(err)
	}
	if cp2.CheckpointSeq != 2 {
		t.Fatalf("seq=%d", cp2.CheckpointSeq)
	}
	latest, err := s.LatestCheckpoint(ctx, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	if latest.CheckpointSeq != 2 || latest.Kind != CheckpointPostLLM {
		t.Fatalf("latest=%+v", latest)
	}
}

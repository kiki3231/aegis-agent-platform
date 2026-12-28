package runstore

import (
	"context"
	"testing"

	"github.com/agent-platform/agent-engine/internal/runstatus"
)

func TestMemoryStoreRejectsRunIDCollisionWithoutReplacingOriginal(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	if _, _, err := store.CreateOrGet(ctx, CreateParams{ID: "same-run", RequestID: "first", UserMessage: "original"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.CreateOrGet(ctx, CreateParams{ID: "same-run", RequestID: "second", UserMessage: "replacement"}); err == nil {
		t.Fatal("run id collision replaced existing run")
	}
	run, err := store.GetByRequestID(ctx, "first")
	if err != nil || run.UserMessage != "original" || run.RequestID != "first" {
		t.Fatalf("original run changed: %+v %v", run, err)
	}
}

func TestMemoryEventProjectionUsesSequenceOrder(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	_, _, err := store.CreateOrGet(ctx, CreateParams{ID: "projection", RequestID: "projection"})
	if err != nil {
		t.Fatal(err)
	}
	for _, events := range [][]Event{
		{{RunID: "projection", EventSeq: 3, RunStatus: runstatus.WaitingConfirm}, {RunID: "projection", EventSeq: 2, RunStatus: runstatus.Running}},
		{{RunID: "projection", EventSeq: 1, RunStatus: runstatus.Pending}},
	} {
		if err = store.AppendEventsBatch(ctx, events); err != nil {
			t.Fatal(err)
		}
		run, _ := store.GetByID(ctx, "projection")
		if run.Status != runstatus.WaitingConfirm || run.LastEventSeq != 3 {
			t.Fatalf("old or reordered event changed projection: %+v", run)
		}
	}
	list, err := store.ListEventsAfter(ctx, "projection", 0)
	if err != nil {
		t.Fatal(err)
	}
	for i, event := range list {
		if event.EventSeq != int64(i+1) {
			t.Fatalf("replay is out of sequence: %+v", list)
		}
	}
	if err = store.AppendEventsBatch(ctx, []Event{{RunID: "projection", EventSeq: 7, RunStatus: runstatus.Succeeded}, {RunID: "projection", EventSeq: 6, RunStatus: runstatus.Failed}}); err != nil {
		t.Fatal(err)
	}
	run, _ := store.GetByID(ctx, "projection")
	if run.Status != runstatus.Failed || run.LastEventSeq != 7 {
		t.Fatalf("first terminal event did not win: %+v", run)
	}
}

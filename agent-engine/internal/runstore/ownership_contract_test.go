package runstore_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"

	"github.com/agent-platform/agent-engine/internal/runstatus"
	"github.com/agent-platform/agent-engine/internal/runstore"
)

func TestMemoryOwnershipContract(t *testing.T) {
	assertOwnershipContract(t, runstore.NewMemoryStore())
}

func assertOwnershipContract(t *testing.T, store runstore.Store) {
	t.Helper()
	s, ok := store.(runstore.OwnedStore)
	if !ok {
		t.Fatal("execution storage must support explicit durable ownership")
	}
	ctx := context.Background()
	id := "ownership-" + t.Name()
	run, _, err := s.CreateOrGet(ctx, runstore.CreateParams{ID: id, RequestID: id})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveCheckpoint(ctx, id, "bootstrap", []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateStatus(ctx, id, runstatus.Pending, runstatus.Running, "", ""); err != nil {
		t.Fatal(err)
	}
	owner := runstore.Ownership{RunID: id, Token: 10}
	claimed, err := s.ClaimOwnership(ctx, owner)
	if err != nil || claimed.FencingToken != 10 || claimed.Status != runstatus.Running {
		t.Fatalf("claim=%+v err=%v", claimed, err)
	}
	if err := s.AppendEvent(ctx, runstore.Event{RunID: id, EventSeq: 1, EventType: "token", FencingToken: 10, RunStatus: runstatus.Running}); err != nil {
		t.Fatal(err)
	}
	for _, token := range []int64{-1, 0, 9, 10} {
		if _, err := s.ClaimOwnership(ctx, runstore.Ownership{RunID: id, Token: token}); err == nil {
			t.Fatalf("claim accepted token %d", token)
		}
	}
	owner.Token = 11
	claimed, err = s.ClaimOwnership(ctx, owner)
	if err != nil || claimed.LastEventSeq != 1 {
		t.Fatalf("fresh claim=%+v err=%v", claimed, err)
	}
	before, _ := s.GetByID(ctx, id)
	stale := runstore.Ownership{RunID: id, Token: 10}
	checks := []struct {
		name string
		call func() error
	}{
		{"stale checkpoint", func() error { _, e := s.SaveCheckpointOwned(ctx, stale, "post_llm", []byte(`{}`)); return e }},
		{"legacy checkpoint", func() error { _, e := s.SaveCheckpoint(ctx, id, "post_tool", []byte(`{}`)); return e }},
		{"stale status", func() error {
			return s.UpdateStatusOwned(ctx, stale, runstatus.Running, runstatus.Failed, "STALE", "old owner")
		}},
		{"legacy status", func() error {
			return s.UpdateStatus(ctx, id, runstatus.Running, runstatus.Failed, "STALE", "old owner")
		}},
		{"stale event", func() error {
			return s.AppendEvent(ctx, runstore.Event{RunID: id, EventSeq: 2, EventType: "error", FencingToken: 10, RunStatus: runstatus.Failed})
		}},
		{"legacy event", func() error {
			return s.AppendEvent(ctx, runstore.Event{RunID: id, EventSeq: 2, EventType: "error", RunStatus: runstatus.Failed})
		}},
		{"implicit claim", func() error {
			return s.AppendEvent(ctx, runstore.Event{RunID: id, EventSeq: 2, EventType: "error", FencingToken: 12, RunStatus: runstatus.Failed})
		}},
	}
	for _, check := range checks {
		t.Run(check.name, func(t *testing.T) {
			if err := check.call(); !errors.Is(err, runstore.ErrFenced) {
				t.Fatalf("want fenced, got %v", err)
			}
			after, _ := s.GetByID(ctx, id)
			if !reflect.DeepEqual(before, after) {
				t.Fatalf("rejected write mutated run\nbefore=%+v\nafter=%+v", before, after)
			}
		})
	}
	const writers = 24
	var wg sync.WaitGroup
	errs := make(chan error, writers)
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			payload := []byte(fmt.Sprintf(`{"writer":%d}`, i))
			cp, e := s.SaveCheckpointOwned(ctx, owner, "post_tool", payload)
			if e == nil {
				cp.Payload[0] = 'x'
			}
			errs <- e
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	cp, err := s.LatestCheckpoint(ctx, id)
	if err != nil || cp.CheckpointSeq != writers+1 || cp.Payload[0] != '{' {
		t.Fatalf("checkpoint=%+v err=%v", cp, err)
	}
	if err := s.UpdateStatusOwned(ctx, owner, runstatus.Running, runstatus.Succeeded, "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ClaimOwnership(ctx, runstore.Ownership{RunID: id, Token: 12}); err == nil {
		t.Fatal("terminal run was claimed")
	}
	_ = run
}

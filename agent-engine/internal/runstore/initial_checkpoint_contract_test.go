package runstore_test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"

	"github.com/agent-platform/agent-engine/internal/runstore"
)

func TestMemoryInitialCheckpointContract(t *testing.T) {
	assertInitialCheckpointContract(t, runstore.NewMemoryStore())
}

func assertInitialCheckpointContract(t *testing.T, store runstore.OwnedStore) {
	t.Helper()
	ctx := context.Background()
	id := fmt.Sprintf("initial-%x", sha256.Sum256([]byte(t.Name())))[:28]
	payload := []byte(`{"messages":[{"role":"user","content":"original"}],"iteration":1}`)
	params := runstore.CreateParams{ID: id, RequestID: id, UserMessage: "original", InitialCheckpoint: &runstore.Checkpoint{Kind: runstore.CheckpointPreLLM, Payload: payload}}
	run, created, err := store.CreateOrGet(ctx, params)
	if err != nil || !created {
		t.Fatalf("create=%+v created=%v err=%v", run, created, err)
	}
	payload[0] = 'x'
	checkpoint, err := store.LatestCheckpoint(ctx, id)
	if err != nil || checkpoint.CheckpointSeq != 1 || checkpoint.RunID != id || checkpoint.Kind != runstore.CheckpointPreLLM || !json.Valid(checkpoint.Payload) {
		t.Fatalf("initial checkpoint=%+v err=%v", checkpoint, err)
	}
	original := *checkpoint
	original.Payload = append([]byte(nil), checkpoint.Payload...)
	checkpoint.Payload[0] = 'x'
	params.ID += "-retry"
	params.UserMessage = "replacement"
	params.InitialCheckpoint.Payload = []byte(`{"messages":[],"iteration":99}`)
	reused, created, err := store.CreateOrGet(ctx, params)
	if err != nil || created || reused.ID != id || reused.UserMessage != "original" {
		t.Fatalf("reuse=%+v created=%v err=%v", reused, created, err)
	}
	checkpoint, err = store.LatestCheckpoint(ctx, id)
	if err != nil || !reflect.DeepEqual(original, *checkpoint) {
		t.Fatalf("retry changed initial checkpoint: before=%+v after=%+v err=%v", original, checkpoint, err)
	}
	owner := runstore.Ownership{RunID: id, Token: 1}
	if _, err := store.ClaimOwnership(ctx, owner); err != nil {
		t.Fatal(err)
	}
	if cp, err := store.SaveCheckpointOwned(ctx, owner, runstore.CheckpointPostLLM, []byte(`{}`)); err != nil || cp.CheckpointSeq != 2 {
		t.Fatalf("owned checkpoint=%+v err=%v", cp, err)
	}

	invalidID := id + "-invalid"
	if _, created, err := store.CreateOrGet(ctx, runstore.CreateParams{ID: invalidID, RequestID: invalidID, InitialCheckpoint: &runstore.Checkpoint{Kind: runstore.CheckpointPreLLM, Payload: []byte(`{invalid`)}}); err == nil || created {
		t.Fatalf("invalid checkpoint accepted: created=%v err=%v", created, err)
	}
	if _, err := store.GetByID(ctx, invalidID); !errors.Is(err, runstore.ErrNotFound) {
		t.Fatalf("failed initial checkpoint left a run: %v", err)
	}
	if _, err := store.GetByRequestID(ctx, invalidID); !errors.Is(err, runstore.ErrNotFound) {
		t.Fatalf("failed initial checkpoint left request identity: %v", err)
	}

	const writers = 8
	var wg sync.WaitGroup
	errs := make(chan error, writers)
	requestID := id + "-concurrent"
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			message := fmt.Sprintf("writer-%d", i)
			body, _ := json.Marshal(map[string]string{"message": message})
			_, _, err := store.CreateOrGet(ctx, runstore.CreateParams{ID: fmt.Sprintf("%s-%d", requestID, i), RequestID: requestID, UserMessage: message, InitialCheckpoint: &runstore.Checkpoint{Kind: runstore.CheckpointPreLLM, Payload: body}})
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	winner, err := store.GetByRequestID(ctx, requestID)
	if err != nil {
		t.Fatal(err)
	}
	checkpoint, err = store.LatestCheckpoint(ctx, winner.ID)
	if err != nil {
		t.Fatal(err)
	}
	var data map[string]string
	if err := json.Unmarshal(checkpoint.Payload, &data); err != nil || checkpoint.CheckpointSeq != 1 || data["message"] != winner.UserMessage {
		t.Fatalf("checkpoint does not belong to winning request: run=%+v checkpoint=%+v data=%v err=%v", winner, checkpoint, data, err)
	}
}

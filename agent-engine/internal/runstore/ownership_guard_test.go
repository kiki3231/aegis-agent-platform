package runstore

import (
	"context"
	"errors"
	"testing"

	"github.com/agent-platform/agent-engine/internal/runstatus"
)

func TestAssertOwnershipRejectsReplacedAndTerminalOwner(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	_, _, err := store.CreateOrGet(ctx, CreateParams{ID: "guard", RequestID: "guard-request"})
	if err != nil {
		t.Fatal(err)
	}
	first := Ownership{RunID: "guard", Token: 1}
	if _, err = store.ClaimOwnership(ctx, first); err != nil {
		t.Fatal(err)
	}
	if err = AssertOwnership(ctx, store, first); err != nil {
		t.Fatal(err)
	}
	second := Ownership{RunID: "guard", Token: 2}
	if _, err = store.ClaimOwnership(ctx, second); err != nil {
		t.Fatal(err)
	}
	if err = AssertOwnership(ctx, store, first); !errors.Is(err, ErrFenced) {
		t.Fatalf("old owner accepted: %v", err)
	}
	if err = store.UpdateStatusOwned(ctx, second, runstatus.Pending, runstatus.Failed, "test", "test"); err != nil {
		t.Fatal(err)
	}
	if err = AssertOwnership(ctx, store, second); !errors.Is(err, ErrFenced) {
		t.Fatalf("terminal owner accepted: %v", err)
	}
}

type failedOwnershipRead struct {
	Store
	err error
}

func (s failedOwnershipRead) GetByID(context.Context, string) (*Run, error) { return nil, s.err }

func TestAssertOwnershipFailsClosedOnReadError(t *testing.T) {
	want := errors.New("database unavailable")
	if err := AssertOwnership(context.Background(), failedOwnershipRead{err: want}, Ownership{RunID: "run", Token: 1}); !errors.Is(err, want) {
		t.Fatalf("read failure was lost: %v", err)
	}
}

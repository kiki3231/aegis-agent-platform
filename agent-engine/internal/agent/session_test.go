package agent

import (
	"context"
	"testing"
)

func TestSessionManagerOldCleanupPreservesReplacement(t *testing.T) {
	manager := NewSessionManager()
	oldCtx, oldDone := manager.Track(context.Background(), "session")
	defer oldDone()
	newCtx, newDone := manager.Track(context.Background(), "session")
	defer newDone()
	oldDone()
	oldDone()
	if oldCtx.Err() != context.Canceled {
		t.Fatalf("old context = %v, want canceled", oldCtx.Err())
	}
	if newCtx.Err() != nil {
		t.Fatalf("replacement was canceled by old cleanup: %v", newCtx.Err())
	}
	if !manager.Cancel("session") {
		t.Fatal("replacement registration was removed by old cleanup")
	}
	if newCtx.Err() != context.Canceled {
		t.Fatalf("replacement context = %v, want canceled", newCtx.Err())
	}
	newDone()
	if manager.Cancel("session") {
		t.Fatal("completed registration remains tracked")
	}
}

func TestSessionManagerCancelTargetsLatestRegistration(t *testing.T) {
	manager := NewSessionManager()
	oldCtx, oldDone := manager.Track(context.Background(), "session")
	defer oldDone()
	newCtx, newDone := manager.Track(context.Background(), "session")
	defer newDone()
	otherCtx, otherDone := manager.Track(context.Background(), "other")
	defer otherDone()
	if !manager.Cancel("session") {
		t.Fatal("latest registration not found")
	}
	if newCtx.Err() != context.Canceled {
		t.Fatalf("latest context = %v, want canceled", newCtx.Err())
	}
	if oldCtx.Err() != nil || otherCtx.Err() != nil {
		t.Fatal("cancel affected another registration")
	}
}

package recovery

import (
	"context"
	"testing"
	"time"

	"github.com/agent-platform/agent-engine/internal/lease"
	"github.com/agent-platform/agent-engine/internal/runstatus"
	"github.com/agent-platform/agent-engine/internal/runstore"
)

func TestScannerMarksStaleRunRecovering(t *testing.T) {
	runs := runstore.NewMemoryStore()
	leases := lease.NewMemoryManager()
	ctx := context.Background()

	r, _, err := runs.CreateOrGet(ctx, runstore.CreateParams{ID: "run-1", RequestID: "req-1", SessionID: "s"})
	if err != nil {
		t.Fatal(err)
	}
	if err := runs.UpdateStatus(ctx, r.ID, runstatus.Pending, runstatus.Running, "", ""); err != nil {
		t.Fatal(err)
	}
	// 人为把 UpdatedAt 拨旧：通过再写一次后无法直接改，改用 StaleAge=0 扫描全部
	// MemoryStore 的 UpdatedAt 是刚才，故用负年龄不可行；直接调用 scan 前先 Expire 并手动调时间。
	// 简化：把 StaleAge 设为未来阈值（before = now+1h）使所有 run 都算 stale。
	s := &Scanner{
		Runs: runs, Leases: leases, OwnerID: "engine-x",
		StaleAge: -time.Hour, LeaseTTL: time.Second,
	}
	s.scanOnce(ctx, nil)

	got, err := runs.GetByID(ctx, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != runstatus.Recovering {
		t.Fatalf("status=%s want RECOVERING", got.Status)
	}
}

func TestScannerSkipsWhenLeaseHeld(t *testing.T) {
	runs := runstore.NewMemoryStore()
	leases := lease.NewMemoryManager()
	ctx := context.Background()
	r, _, _ := runs.CreateOrGet(ctx, runstore.CreateParams{ID: "run-2", RequestID: "req-2", SessionID: "s"})
	_ = runs.UpdateStatus(ctx, r.ID, runstatus.Pending, runstatus.Running, "", "")
	if _, err := leases.Acquire(ctx, r.ID, "owner-live", time.Minute); err != nil {
		t.Fatal(err)
	}
	s := &Scanner{Runs: runs, Leases: leases, OwnerID: "engine-x", StaleAge: -time.Hour, LeaseTTL: time.Second}
	s.scanOnce(ctx, nil)
	got, _ := runs.GetByID(ctx, r.ID)
	if got.Status != runstatus.Running {
		t.Fatalf("should remain RUNNING, got %s", got.Status)
	}
}

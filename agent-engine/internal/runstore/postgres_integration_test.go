//go:build integration

package runstore_test

import (
	"context"
	_ "embed"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/agent-platform/agent-engine/internal/runstatus"
	"github.com/agent-platform/agent-engine/internal/runstore"
)

//go:embed testdata/schema_runstore.sql
var schemaRunstoreSQL string

// TestPostgresStoreContract 用 Testcontainers 验证 Postgres 持久化契约：
// request_id 幂等、event_seq 去重、ListEventsAfter 续传、checkpoint。
// 默认 CI 不跑；本地/具备 Docker 时：
//
//	go test -tags=integration ./internal/runstore/ -count=1 -v
func TestPostgresStoreContract(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	container, err := postgres.Run(ctx,
		"postgres:16-alpine",
		postgres.WithDatabase("agent_platform"),
		postgres.WithUsername("agent"),
		postgres.WithPassword("agent123"),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).
				WithStartupTimeout(60*time.Second),
		),
	)
	if err != nil {
		t.Fatalf("start postgres container: %v", err)
	}
	t.Cleanup(func() {
		termCtx, termCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer termCancel()
		_ = container.Terminate(termCtx)
	})

	dsn, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	if err := runstore.ApplyMigration(ctx, pool, schemaRunstoreSQL); err != nil {
		t.Fatalf("apply schema: %v", err)
	}

	store, err := runstore.NewPostgresStore(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	t.Run("durable ownership", func(t *testing.T) { assertOwnershipContract(t, store) })
	t.Run("atomic initial checkpoint", func(t *testing.T) { assertInitialCheckpointContract(t, store) })

	p := runstore.CreateParams{
		ID: "run-pg-1", RequestID: "req-pg-1", SessionID: "s1", AgentID: "42",
		DefinitionSnapshot: []byte(`{"model":"m"}`), DefinitionHash: "abc", UserMessage: "hi",
	}
	r1, created1, err := store.CreateOrGet(ctx, p)
	if err != nil || !created1 {
		t.Fatalf("first create: created=%v err=%v", created1, err)
	}
	p2 := p
	p2.ID = "run-pg-2"
	r2, created2, err := store.CreateOrGet(ctx, p2)
	if err != nil {
		t.Fatal(err)
	}
	if created2 || r1.ID != r2.ID {
		t.Fatalf("request_id idempotency failed: created2=%v id1=%s id2=%s", created2, r1.ID, r2.ID)
	}

	if err := store.UpdateStatus(ctx, r1.ID, runstatus.Pending, runstatus.Running, "", ""); err != nil {
		t.Fatal(err)
	}
	e := runstore.Event{
		RunID: r1.ID, EventSeq: 1, EventType: "token",
		Data: []byte(`{"content":"a"}`), RunStatus: runstatus.Running,
	}
	if err := store.AppendEvent(ctx, e); err != nil {
		t.Fatal(err)
	}
	if err := store.AppendEvent(ctx, e); err != nil {
		t.Fatal(err)
	}
	for i := int64(2); i <= 4; i++ {
		if err := store.AppendEvent(ctx, runstore.Event{
			RunID: r1.ID, EventSeq: i, EventType: "token",
			Data: []byte(`{}`), RunStatus: runstatus.Running,
		}); err != nil {
			t.Fatal(err)
		}
	}
	evs, err := store.ListEventsAfter(ctx, r1.ID, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 2 || evs[0].EventSeq != 3 || evs[1].EventSeq != 4 {
		t.Fatalf("ListEventsAfter unexpected: %+v", evs)
	}
	got, err := store.GetByID(ctx, r1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.LastEventSeq != 4 {
		t.Fatalf("last_event_seq=%d", got.LastEventSeq)
	}

	t.Run("duplicate event cannot change run status", func(t *testing.T) {
		if err := store.AppendEvent(ctx, runstore.Event{
			RunID: r1.ID, EventSeq: 4, EventType: "done", Data: []byte(`{}`), RunStatus: runstatus.Succeeded,
		}); err != nil {
			t.Fatal(err)
		}
		run, err := store.GetByID(ctx, r1.ID)
		if err != nil || run.Status != runstatus.Running {
			t.Fatalf("duplicate replay changed run status: run=%+v err=%v", run, err)
		}
	})

	cp1, err := store.SaveCheckpoint(ctx, r1.ID, runstore.CheckpointPreLLM, []byte(`{"i":1}`))
	if err != nil {
		t.Fatal(err)
	}
	if cp1.CheckpointSeq != 1 {
		t.Fatalf("checkpoint seq=%d", cp1.CheckpointSeq)
	}
	_, err = store.SaveCheckpoint(ctx, r1.ID, runstore.CheckpointPostLLM, []byte(`{"i":1,"done":true}`))
	if err != nil {
		t.Fatal(err)
	}
	latest, err := store.LatestCheckpoint(ctx, r1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if latest.CheckpointSeq != 2 || latest.Kind != runstore.CheckpointPostLLM {
		t.Fatalf("latest=%+v", latest)
	}

	t.Run("concurrent checkpoints have contiguous sequence", func(t *testing.T) {
		const writers = 24
		start := make(chan struct{})
		errors := make(chan error, writers)
		var workers sync.WaitGroup
		for i := range writers {
			workers.Add(1)
			go func() {
				defer workers.Done()
				<-start
				_, err := store.SaveCheckpoint(ctx, r1.ID, runstore.CheckpointPreLLM, []byte(fmt.Sprintf(`{"writer":%d}`, i)))
				errors <- err
			}()
		}
		close(start)
		workers.Wait()
		close(errors)
		for err := range errors {
			if err != nil {
				t.Errorf("concurrent checkpoint: %v", err)
			}
		}
		latest, err := store.LatestCheckpoint(ctx, r1.ID)
		if err != nil || latest.CheckpointSeq != 2+writers {
			t.Fatalf("latest checkpoint=%+v err=%v, want seq=%d", latest, err, 2+writers)
		}
	})
}

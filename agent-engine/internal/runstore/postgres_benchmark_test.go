//go:build integration

package runstore_test

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/agent-platform/agent-engine/internal/runstatus"
	"github.com/agent-platform/agent-engine/internal/runstore"
)

func BenchmarkPostgresAppendBatch32(b *testing.B) {
	benchmarkPostgresAppendBatch32(b, 0)
}

func BenchmarkPostgresAppendOwnedBatch32(b *testing.B) {
	benchmarkPostgresAppendBatch32(b, 37)
}

func benchmarkPostgresAppendBatch32(b *testing.B, token int64) {
	dsn := os.Getenv("RUNSTORE_BENCH_DSN")
	if dsn == "" {
		b.Fatal("set RUNSTORE_BENCH_DSN to an isolated PostgreSQL database")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		b.Fatal(err)
	}
	defer admin.Close()
	schema := "bench_events_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+quoted); err != nil {
		b.Fatal(err)
	}
	defer func() {
		if _, err := admin.Exec(ctx, "DROP SCHEMA "+quoted+" CASCADE"); err != nil {
			b.Errorf("drop benchmark schema: %v", err)
		}
	}()
	parsed, err := url.Parse(dsn)
	if err != nil {
		b.Fatal(err)
	}
	query := parsed.Query()
	query.Set("search_path", schema)
	parsed.RawQuery = query.Encode()
	store, err := runstore.NewPostgresStore(ctx, parsed.String())
	if err != nil {
		b.Fatal(err)
	}
	defer store.Close()
	if err := runstore.ApplyMigration(ctx, store.Pool(), schemaRunstoreSQL); err != nil {
		b.Fatal(err)
	}
	if _, _, err := store.CreateOrGet(ctx, runstore.CreateParams{ID: "benchmark-run", RequestID: "benchmark-request"}); err != nil {
		b.Fatal(err)
	}
	// Establish identical durable ownership in both revisions outside the timer.
	// The original revision predates the explicit ownership API.
	if _, err := store.Pool().Exec(ctx, "UPDATE agent_runs SET fencing_token=$1 WHERE id='benchmark-run'", token); err != nil {
		b.Fatal(err)
	}
	events := make([]runstore.Event, 32)
	for i := range events {
		events[i] = runstore.Event{RunID: "benchmark-run", FencingToken: token, EventType: "token", Data: []byte(`{"content":"a realistic streamed token"}`), RunStatus: runstatus.Running}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		for j := range events {
			events[j].EventSeq = int64(i*len(events) + j + 1)
		}
		if err := store.AppendEventsBatch(ctx, events); err != nil {
			b.Fatal(err)
		}
	}
	b.StopTimer()
	var count int64
	if err := store.Pool().QueryRow(ctx, "SELECT count(*) FROM run_events WHERE run_id='benchmark-run'").Scan(&count); err != nil {
		b.Fatal(err)
	}
	run, err := store.GetByID(ctx, "benchmark-run")
	if err != nil || count != int64(b.N*len(events)) || run.LastEventSeq != count || run.Status != runstatus.Running || run.FencingToken != token {
		b.Fatal(fmt.Sprintf("persisted work mismatch: rows=%d run=%+v err=%v", count, run, err))
	}
	b.ReportMetric(float64(count)/b.Elapsed().Seconds(), "events/s")
}

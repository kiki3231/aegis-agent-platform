//go:build integration

package store

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/agent-platform/agent-ingest/internal/chunk"
	"github.com/agent-platform/agent-ingest/internal/message"
)

func integrationStore(t testing.TB) (*Store, context.Context) {
	t.Helper()
	dsn := os.Getenv("INGEST_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set INGEST_TEST_POSTGRES_DSN to an isolated PostgreSQL with pgvector")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	t.Cleanup(cancel)
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	schema := fmt.Sprintf("aegis_ingest_%d", time.Now().UnixNano())
	identifier := pgx.Identifier{schema}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+identifier); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		if _, err := admin.Exec(cleanupCtx, "DROP SCHEMA "+identifier+" CASCADE"); err != nil {
			t.Errorf("clean isolated test schema: %v", err)
		}
	})
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema + ",public"
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	ddl, err := os.ReadFile(filepath.Join("..", "..", "..", "deploy", "init.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, string(ddl)); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO knowledge_bases(id,name) VALUES (9876,'isolated-ingest-test')"); err != nil {
		t.Fatal(err)
	}
	return New(pool), ctx
}

func processVersion(t testing.TB, ctx context.Context, st *Store, id, content string) (bool, int64) {
	t.Helper()
	msg := &message.DocIngest{MessageID: id, KBID: 9876, ExternalID: "document", Title: "Test document", ContentType: "markdown", Content: content}
	raw, err := json.Marshal(msg)
	if err != nil {
		t.Fatal(err)
	}
	skipped, docID, err := st.ProcessMarkdown(ctx, "doc.ingest", raw, msg, []chunk.Chunk{{Index: 0, Content: content}}, 1200)
	if err != nil {
		t.Fatal(err)
	}
	return skipped, docID
}

func testVector() []float32 {
	vec := make([]float32, 1536)
	vec[0] = 1
	return vec
}

func TestStoreRejectsStaleChunkEmbeddings(t *testing.T) {
	st, ctx := integrationStore(t)
	_, docID := processVersion(t, ctx, st, "first", "old content")
	oldChunks, err := st.ChunksNeedingEmbed(ctx, docID)
	if err != nil {
		t.Fatal(err)
	}
	_, newerDocID := processVersion(t, ctx, st, "second", "new content")
	if newerDocID != docID {
		t.Fatalf("document ID changed: %d != %d", newerDocID, docID)
	}
	if err := st.WriteEmbeddings(ctx, docID, map[int][]float32{oldChunks[0].Index: testVector()}); err == nil {
		t.Fatal("stale embedding write succeeded after document replacement")
	}
	var content string
	var embedded bool
	if err := st.Pool().QueryRow(ctx, "SELECT content, embedding IS NOT NULL FROM kb_chunks WHERE doc_id=$1", docID).Scan(&content, &embedded); err != nil {
		t.Fatal(err)
	}
	if content != "new content" || embedded {
		t.Fatalf("new document corrupted: content=%q embedded=%v", content, embedded)
	}
}

func TestStoreCannotCompleteUnembeddedDocument(t *testing.T) {
	st, ctx := integrationStore(t)
	_, docID := processVersion(t, ctx, st, "pending", "content")
	if err := st.MarkDocumentDone(ctx, docID); err == nil {
		t.Fatal("unembedded document marked done")
	}
	var status, outboxStatus string
	if err := st.Pool().QueryRow(ctx, "SELECT status FROM kb_documents WHERE id=$1", docID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if err := st.Pool().QueryRow(ctx, "SELECT status FROM outbox_events WHERE aggregate_type='kb_document' AND aggregate_id=$1", fmt.Sprint(docID)).Scan(&outboxStatus); err != nil {
		t.Fatal(err)
	}
	if status != "chunked" || outboxStatus != "PENDING" {
		t.Fatalf("premature completion: document=%s outbox=%s", status, outboxStatus)
	}
}

func TestStoreDuplicateMessageKeepsChunksAndOutbox(t *testing.T) {
	st, ctx := integrationStore(t)
	_, docID := processVersion(t, ctx, st, "replay", "content")
	skipped, replayID := processVersion(t, ctx, st, "replay", "content")
	if !skipped || replayID != docID {
		t.Fatalf("duplicate skipped=%v doc=%d want %d", skipped, replayID, docID)
	}
	var chunks, outbox int
	if err := st.Pool().QueryRow(ctx, "SELECT count(*) FROM kb_chunks WHERE doc_id=$1", docID).Scan(&chunks); err != nil {
		t.Fatal(err)
	}
	if err := st.Pool().QueryRow(ctx, "SELECT count(*) FROM outbox_events WHERE aggregate_type='kb_document'").Scan(&outbox); err != nil {
		t.Fatal(err)
	}
	if chunks != 1 || outbox != 1 {
		t.Fatalf("chunks=%d outbox=%d, want one each", chunks, outbox)
	}
}

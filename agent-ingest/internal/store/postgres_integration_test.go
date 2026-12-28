//go:build integration

package store

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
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
		t.Fatal("set INGEST_TEST_POSTGRES_DSN to an isolated PostgreSQL with pgvector")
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
	if err := st.WriteEmbeddings(ctx, docID, map[int64][]float32{oldChunks[0].ID: testVector()}); err == nil {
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
	if err := st.CompleteDocument(ctx, docID); err == nil {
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

func TestStoreCompletesDocumentAndOutboxAtomically(t *testing.T) {
	st, ctx := integrationStore(t)
	_, docID := processVersion(t, ctx, st, "atomic", "content")
	chunks, err := st.ChunksNeedingEmbed(ctx, docID)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.WriteEmbeddings(ctx, docID, map[int64][]float32{chunks[0].ID: testVector()}); err != nil {
		t.Fatal(err)
	}
	_, err = st.Pool().Exec(ctx, `
		CREATE FUNCTION reject_completion() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'simulated outbox write failure'; END $$;
		CREATE TRIGGER reject_completion BEFORE UPDATE ON outbox_events
		FOR EACH ROW EXECUTE FUNCTION reject_completion()`)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.CompleteDocument(ctx, docID); err == nil {
		t.Fatal("completion succeeded despite failed outbox write")
	}
	var status string
	if err := st.Pool().QueryRow(ctx, "SELECT status FROM kb_documents WHERE id=$1", docID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "chunked" {
		t.Fatalf("document status=%s after rollback, want chunked", status)
	}
	if _, err := st.Pool().Exec(ctx, "DROP TRIGGER reject_completion ON outbox_events"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := st.CompleteDocument(ctx, docID); err != nil {
			t.Fatal(err)
		}
	}
	var published int
	if err := st.Pool().QueryRow(ctx, "SELECT count(*) FROM outbox_events WHERE aggregate_type='kb_document' AND status='PUBLISHED'").Scan(&published); err != nil {
		t.Fatal(err)
	}
	if published != 1 {
		t.Fatalf("published=%d, want 1", published)
	}
}

func TestStoreRollsBackAllEmbeddingsWhenAnyChunkIsStale(t *testing.T) {
	st, ctx := integrationStore(t)
	_, docID := processVersion(t, ctx, st, "mixed", "content")
	chunks, err := st.ChunksNeedingEmbed(ctx, docID)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.WriteEmbeddings(ctx, docID, map[int64][]float32{chunks[0].ID: testVector(), -1: testVector()}); err == nil {
		t.Fatal("mixed stale batch accepted")
	}
	need, err := st.ChunksNeedingEmbed(ctx, docID)
	if err != nil {
		t.Fatal(err)
	}
	if len(need) != 1 {
		t.Fatalf("partial embeddings committed, unembedded chunks=%d", len(need))
	}
}

func TestStoreSerializesConcurrentFirstDocumentVersions(t *testing.T) {
	st, ctx := integrationStore(t)
	if _, err := st.Pool().Exec(ctx, `
		CREATE FUNCTION pause_document_insert() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN PERFORM pg_sleep(0.1); RETURN NEW; END $$;
		CREATE TRIGGER pause_document_insert BEFORE INSERT ON kb_documents
		FOR EACH ROW EXECUTE FUNCTION pause_document_insert()`); err != nil {
		t.Fatal(err)
	}
	const workers = 8
	var group sync.WaitGroup
	start := make(chan struct{})
	errors := make(chan error, workers)
	for i := range workers {
		group.Add(1)
		go func() {
			defer group.Done()
			<-start
			content := fmt.Sprintf("version %d", i)
			msg := &message.DocIngest{MessageID: fmt.Sprintf("concurrent-%d", i), KBID: 9876, ExternalID: "concurrent", Title: content, ContentType: "markdown", Content: content}
			raw, err := json.Marshal(msg)
			if err != nil {
				errors <- err
				return
			}
			_, _, err = st.ProcessMarkdown(ctx, "doc.ingest", raw, msg, []chunk.Chunk{{Index: 0, Content: content}}, 1200)
			errors <- err
		}()
	}
	close(start)
	group.Wait()
	close(errors)
	for err := range errors {
		if err != nil {
			t.Errorf("concurrent document version failed: %v", err)
		}
	}
	var docs, chunks, inbox int
	if err := st.Pool().QueryRow(ctx, `SELECT
		(SELECT count(*) FROM kb_documents WHERE external_id='concurrent'),
		(SELECT count(*) FROM kb_chunks),
		(SELECT count(*) FROM ingest_inbox WHERE status='DONE')`).Scan(&docs, &chunks, &inbox); err != nil {
		t.Fatal(err)
	}
	if docs != 1 || chunks != 1 || inbox != workers {
		t.Fatalf("documents=%d chunks=%d completed messages=%d, want 1/1/%d", docs, chunks, inbox, workers)
	}
}

func TestStoreWritesMultipleEmbeddingsByChunkIdentity(t *testing.T) {
	st, ctx := integrationStore(t)
	msg := &message.DocIngest{MessageID: "many-chunks", KBID: 9876, ExternalID: "many-chunks", Title: "Multiple chunks", ContentType: "markdown", Content: "one two three"}
	raw, err := json.Marshal(msg)
	if err != nil {
		t.Fatal(err)
	}
	wantChunks := []chunk.Chunk{{Index: 0, Content: "one"}, {Index: 1, Content: "two"}, {Index: 2, Content: "three"}}
	_, docID, err := st.ProcessMarkdown(ctx, "doc.ingest", raw, msg, wantChunks, 1200)
	if err != nil {
		t.Fatal(err)
	}
	chunks, err := st.ChunksNeedingEmbed(ctx, docID)
	if err != nil {
		t.Fatal(err)
	}
	if len(chunks) != len(wantChunks) {
		t.Fatalf("chunks=%d, want %d", len(chunks), len(wantChunks))
	}
	vectors := make(map[int64][]float32, len(chunks))
	for i, c := range chunks {
		if c.Index != i || c.Content != wantChunks[i].Content {
			t.Fatalf("chunk %d=%+v, want %+v", i, c, wantChunks[i])
		}
		vector := make([]float32, 1536)
		vector[i] = 1
		vectors[c.ID] = vector
	}
	if err := st.WriteEmbeddings(ctx, docID, vectors); err != nil {
		t.Fatal(err)
	}
	if err := st.CompleteDocument(ctx, docID); err != nil {
		t.Fatal(err)
	}
	for id, vector := range vectors {
		literal, err := vectorLiteral(vector)
		if err != nil {
			t.Fatal(err)
		}
		var distance float64
		if err := st.Pool().QueryRow(ctx, "SELECT embedding <-> $1::vector FROM kb_chunks WHERE id=$2", literal, id).Scan(&distance); err != nil {
			t.Fatal(err)
		}
		if distance != 0 {
			t.Fatalf("chunk %d embedding distance=%f, want 0", id, distance)
		}
	}
}

func TestStoreValidatesEmbeddingDimensionsAgainstSchema(t *testing.T) {
	st, ctx := integrationStore(t)
	if err := st.ValidateEmbeddingDimensions(ctx, 1536); err != nil {
		t.Fatalf("default schema rejected matching dimensions: %v", err)
	}
	for _, dimensions := range []int{8, 0, -1} {
		if err := st.ValidateEmbeddingDimensions(ctx, dimensions); err == nil {
			t.Errorf("accepted incompatible dimensions=%d for vector(1536)", dimensions)
		}
	}
	if _, err := st.Pool().Exec(ctx, "ALTER TABLE kb_chunks ALTER COLUMN embedding TYPE vector(3)"); err != nil {
		t.Fatal(err)
	}
	if err := st.ValidateEmbeddingDimensions(ctx, 3); err != nil {
		t.Fatalf("custom schema rejected matching dimensions: %v", err)
	}
	if err := st.ValidateEmbeddingDimensions(ctx, 1536); err == nil {
		t.Fatal("accepted default dimensions against custom vector(3) schema")
	}
	if _, err := st.Pool().Exec(ctx, "DROP INDEX idx_kb_chunks_embedding; ALTER TABLE kb_chunks ALTER COLUMN embedding TYPE text USING embedding::text"); err != nil {
		t.Fatal(err)
	}
	if err := st.ValidateEmbeddingDimensions(ctx, 3); err == nil {
		t.Fatal("accepted a text column as vector storage")
	}
}

//go:build integration

package store

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/agent-platform/agent-ingest/internal/chunk"
	"github.com/agent-platform/agent-ingest/internal/message"
)

// BenchmarkStoreDocumentIngest measures the complete durable storage path.
// Embeddings are prepared locally so model/network variability is excluded.
func BenchmarkStoreDocumentIngest(b *testing.B) {
	st, ctx := integrationStore(b)
	const count = 100
	chunks := make([]chunk.Chunk, count)
	for i := range chunks {
		chunks[i] = chunk.Chunk{Index: i, Content: strings.Repeat("x", 1200)}
	}
	content := strings.Repeat("x", count*1200)
	vector := testVector()
	var chunkTime, embedTime time.Duration
	b.ReportAllocs()
	b.SetBytes(int64(len(content)))
	b.ResetTimer()
	for i := range b.N {
		id := fmt.Sprintf("benchmark-%d", i)
		msg := &message.DocIngest{MessageID: id, KBID: 9876, ExternalID: id, Title: id, ContentType: "markdown", Content: content}
		raw, err := json.Marshal(msg)
		if err != nil {
			b.Fatal(err)
		}
		started := time.Now()
		_, docID, err := st.ProcessMarkdown(ctx, "doc.ingest", raw, msg, chunks, 1200)
		chunkTime += time.Since(started)
		if err != nil {
			b.Fatal(err)
		}
		pending, err := st.ChunksNeedingEmbed(ctx, docID)
		if err != nil {
			b.Fatal(err)
		}
		if len(pending) != count {
			b.Fatalf("pending chunks=%d, want %d", len(pending), count)
		}
		vectors := make(map[int64][]float32, count)
		for _, c := range pending {
			vectors[c.ID] = vector
		}
		started = time.Now()
		if err := st.WriteEmbeddings(ctx, docID, vectors); err != nil {
			b.Fatal(err)
		}
		embedTime += time.Since(started)
		if err := st.CompleteDocument(ctx, docID); err != nil {
			b.Fatal(err)
		}
	}
	b.StopTimer()
	var documents, embedded, completed int
	if err := st.Pool().QueryRow(ctx, `SELECT
		(SELECT count(*) FROM kb_documents WHERE status='done'),
		(SELECT count(*) FROM kb_chunks WHERE embedding IS NOT NULL),
		(SELECT count(*) FROM outbox_events WHERE status='PUBLISHED')`).Scan(&documents, &embedded, &completed); err != nil {
		b.Fatal(err)
	}
	if documents != b.N || embedded != b.N*count || completed != b.N {
		b.Fatalf("verified documents/chunks/outbox=%d/%d/%d, want %d/%d/%d", documents, embedded, completed, b.N, b.N*count, b.N)
	}
	b.ReportMetric(float64(chunkTime.Microseconds())/float64(b.N)/1000, "chunk-ms/doc")
	b.ReportMetric(float64(embedTime.Microseconds())/float64(b.N)/1000, "embed-ms/doc")
	b.ReportMetric(count, "chunks/doc")
	b.ReportMetric(0, "errors")
}

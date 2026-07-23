package ingest

import (
	"context"
	"errors"
	"testing"

	"github.com/agent-platform/agent-ingest/internal/embed"
)

func TestPipeline_DedupSameMessage(t *testing.T) {
	store := NewMemoryProcessor()
	p := &Pipeline{
		Store:    store,
		Embedder: embed.NewMockClient(8),
		Topic:    "doc.ingest",
		MaxRunes: 1200,
	}
	raw := []byte(`{
		"message_id":"dup-1",
		"kb_id":1,
		"title":"Guide",
		"content_type":"markdown",
		"content":"# A\n\nhello\n\n## B\n\nworld\n"
	}`)
	if err := p.Handle(context.Background(), raw); err != nil {
		t.Fatal(err)
	}
	if err := p.Handle(context.Background(), raw); err != nil {
		t.Fatal(err)
	}
	if store.OutboxCount() != 1 {
		t.Fatalf("outbox writes=%d want 1", store.OutboxCount())
	}
	if store.ChunkCount(1) < 2 {
		t.Fatalf("chunks=%d", store.ChunkCount(1))
	}
	if store.EmbedCount(1) != store.ChunkCount(1) {
		t.Fatalf("embeds=%d chunks=%d", store.EmbedCount(1), store.ChunkCount(1))
	}
	if !store.IsDone(1) {
		t.Fatal("doc should be done")
	}
	// 第二次重放：无需再写向量，但会再尝试 MarkPublished
	if store.PublishedCount() < 1 {
		t.Fatalf("published=%d", store.PublishedCount())
	}
}

func TestPipeline_RejectUnsupportedType(t *testing.T) {
	p := &Pipeline{
		Store:    NewMemoryProcessor(),
		Embedder: embed.NewMockClient(8),
		Topic:    "doc.ingest",
		MaxRunes: 1200,
	}
	raw := []byte(`{"message_id":"x","kb_id":1,"title":"T","content_type":"pdf","content":"bin"}`)
	err := p.Handle(context.Background(), raw)
	if err == nil {
		t.Fatal("expected error")
	}
	var perm *PermanentError
	if !errors.As(err, &perm) {
		t.Fatalf("want PermanentError, got %T: %v", err, err)
	}
}

func TestPipeline_EmbedAfterChunk(t *testing.T) {
	store := NewMemoryProcessor()
	p := &Pipeline{
		Store:    store,
		Embedder: embed.NewMockClient(4),
		Topic:    "doc.ingest",
		MaxRunes: 1200,
	}
	raw := []byte(`{"message_id":"e1","kb_id":1,"title":"T","content_type":"markdown","content":"# H\n\nbody text here\n"}`)
	if err := p.Handle(context.Background(), raw); err != nil {
		t.Fatal(err)
	}
	if store.EmbedCount(1) == 0 {
		t.Fatal("expected embeddings")
	}
}

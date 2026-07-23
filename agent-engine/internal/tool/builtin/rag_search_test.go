package builtin

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/agent-platform/agent-engine/internal/rag"
)

func TestRAGSearch_Handler(t *testing.T) {
	store := rag.NewMemoryStore()
	emb := rag.NewMockEmbedder(8)
	qv, _ := emb.Embed(context.Background(), []string{"hello world"})
	store.Add(rag.Hit{ChunkID: 1, DocID: 1, KBID: 9, Title: "Doc", Source: "x.md", Content: "hello world content", ChunkIndex: 0}, qv[0])
	svc := &rag.Service{Store: store, Embedder: emb}
	h := NewRAGSearch(svc)

	ctx := rag.WithKBIDs(context.Background(), []int64{9})
	out, err := h(ctx, json.RawMessage(`{"query":"hello world","top_k":3}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "citation") || !strings.Contains(out, "hello") {
		t.Fatalf("out=%s", out)
	}
}

func TestRAGSearch_RequiresKB(t *testing.T) {
	svc := &rag.Service{Store: rag.NewMemoryStore(), Embedder: rag.NewMockEmbedder(4)}
	h := NewRAGSearch(svc)
	_, err := h(context.Background(), json.RawMessage(`{"query":"x"}`))
	if err == nil {
		t.Fatal("expected error")
	}
}

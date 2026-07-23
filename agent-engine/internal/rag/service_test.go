package rag

import (
	"context"
	"encoding/json"
	"testing"
)

func TestService_HybridWithMemory(t *testing.T) {
	store := NewMemoryStore()
	emb := NewMockEmbedder(8)
	// 准备文档：query 与 doc1 同文 → 向量接近；doc2 含关键词
	qText := "install linux agent"
	qv, _ := emb.Embed(context.Background(), []string{qText})
	d1, _ := emb.Embed(context.Background(), []string{qText + " steps"})
	d2, _ := emb.Embed(context.Background(), []string{"unrelated vectors"})

	store.Add(Hit{ChunkID: 1, DocID: 10, KBID: 1, Title: "Install", Source: "a.md", Content: "install linux agent guide", ChunkIndex: 0}, d1[0])
	store.Add(Hit{ChunkID: 2, DocID: 11, KBID: 1, Title: "Other", Source: "b.md", Content: "install linux agent FAQ", ChunkIndex: 0}, d2[0])
	store.Add(Hit{ChunkID: 3, DocID: 12, KBID: 2, Title: "WrongKB", Source: "c.md", Content: "install linux agent", ChunkIndex: 0}, qv[0])

	svc := &Service{Store: store, Embedder: emb}
	hits, err := svc.Search(context.Background(), Query{Text: qText, KBIDs: []int64{1}, TopK: 5})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) == 0 {
		t.Fatal("no hits")
	}
	for _, h := range hits {
		if h.KBID != 1 {
			t.Fatalf("kb leak: %+v", h)
		}
		if h.Citation == "" {
			t.Fatal("citation")
		}
	}
	raw, _ := json.Marshal(hits)
	if len(raw) < 10 {
		t.Fatal("json")
	}
}

package rag

import "testing"

func TestFuseRRF_PrefersConsensus(t *testing.T) {
	a := Hit{ChunkID: 1, Title: "A", Content: "a"}
	b := Hit{ChunkID: 2, Title: "B", Content: "b"}
	c := Hit{ChunkID: 3, Title: "C", Content: "c"}

	vector := []Ranked{
		{Key: "1", Hit: a},
		{Key: "2", Hit: b},
		{Key: "3", Hit: c},
	}
	fts := []Ranked{
		{Key: "2", Hit: b},
		{Key: "1", Hit: a},
		{Key: "3", Hit: c},
	}
	out := FuseRRF([][]Ranked{vector, fts}, 60, 3)
	if len(out) != 3 {
		t.Fatalf("len=%d", len(out))
	}
	// chunk 1 与 2 都在两路靠前；2 在 FTS 第 1、向量第 2 → 通常最高或并列靠前
	if out[0].ChunkID != 2 && out[0].ChunkID != 1 {
		t.Fatalf("top=%d want 1 or 2", out[0].ChunkID)
	}
	if out[0].Citation == "" {
		t.Fatal("missing citation")
	}
	if out[0].Score <= 0 {
		t.Fatal("score")
	}
}

func TestFuseRRF_TopN(t *testing.T) {
	var list []Ranked
	for i := 1; i <= 10; i++ {
		list = append(list, Ranked{Key: itoa(i), Hit: Hit{ChunkID: int64(i)}})
	}
	out := FuseRRF([][]Ranked{list}, 60, 5)
	if len(out) != 5 {
		t.Fatalf("len=%d", len(out))
	}
}

package rag

import (
	"context"
	"fmt"
)

// Store 两路检索后端。
type Store interface {
	VectorSearch(ctx context.Context, kbIDs []int64, embedding []float32, limit int) ([]Ranked, error)
	FullTextSearch(ctx context.Context, kbIDs []int64, query string, limit int) ([]Ranked, error)
}

// Embedder 查询向量化。
type Embedder interface {
	Embed(ctx context.Context, texts []string) ([][]float32, error)
	Dims() int
}

// Query 混合检索请求。
type Query struct {
	Text  string
	KBIDs []int64
	TopK  int
	// CandidateLimit 每路召回条数，默认 max(TopK*4, 20)
	CandidateLimit int
	RRFK           int
}

// Service 向量 + 全文 + RRF。
type Service struct {
	Store    Store
	Embedder Embedder
}

func (s *Service) Search(ctx context.Context, q Query) ([]Hit, error) {
	if s == nil || s.Store == nil || s.Embedder == nil {
		return nil, fmt.Errorf("rag service not configured")
	}
	if q.Text == "" {
		return nil, fmt.Errorf("query text required")
	}
	if len(q.KBIDs) == 0 {
		return nil, fmt.Errorf("kb_ids required")
	}
	topK := q.TopK
	if topK <= 0 {
		topK = 5
	}
	cand := q.CandidateLimit
	if cand <= 0 {
		cand = topK * 4
		if cand < 20 {
			cand = 20
		}
	}
	rrfk := q.RRFK
	if rrfk <= 0 {
		rrfk = 60
	}

	vecs, err := s.Embedder.Embed(ctx, []string{q.Text})
	if err != nil {
		return nil, fmt.Errorf("embed query: %w", err)
	}
	if len(vecs) != 1 {
		return nil, fmt.Errorf("embed returned %d vectors", len(vecs))
	}

	vecHits, err := s.Store.VectorSearch(ctx, q.KBIDs, vecs[0], cand)
	if err != nil {
		return nil, fmt.Errorf("vector search: %w", err)
	}
	ftsHits, err := s.Store.FullTextSearch(ctx, q.KBIDs, q.Text, cand)
	if err != nil {
		return nil, fmt.Errorf("fts search: %w", err)
	}
	return FuseRRF([][]Ranked{vecHits, ftsHits}, rrfk, topK), nil
}

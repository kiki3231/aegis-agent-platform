package rag

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// PostgresStore 基于 pgvector + tsvector 的检索。
type PostgresStore struct {
	pool *pgxpool.Pool
}

func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore {
	return &PostgresStore{pool: pool}
}

func (s *PostgresStore) VectorSearch(ctx context.Context, kbIDs []int64, embedding []float32, limit int) ([]Ranked, error) {
	if len(kbIDs) == 0 || len(embedding) == 0 || limit <= 0 {
		return nil, nil
	}
	lit, err := vectorLiteral(embedding)
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT c.id, c.doc_id, c.chunk_index, c.content, d.title, d.source, d.kb_id,
		       1 - (c.embedding <=> $1::vector) AS score
		FROM kb_chunks c
		JOIN kb_documents d ON d.id = c.doc_id
		WHERE d.kb_id = ANY($2::bigint[])
		  AND d.status = 'done'
		  AND c.embedding IS NOT NULL
		ORDER BY c.embedding <=> $1::vector
		LIMIT $3`, lit, kbIDs, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRanked(rows)
}

func (s *PostgresStore) FullTextSearch(ctx context.Context, kbIDs []int64, query string, limit int) ([]Ranked, error) {
	if len(kbIDs) == 0 || strings.TrimSpace(query) == "" || limit <= 0 {
		return nil, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT c.id, c.doc_id, c.chunk_index, c.content, d.title, d.source, d.kb_id,
		       ts_rank(c.tsv, plainto_tsquery('simple', $1)) AS score
		FROM kb_chunks c
		JOIN kb_documents d ON d.id = c.doc_id
		WHERE d.kb_id = ANY($2::bigint[])
		  AND d.status = 'done'
		  AND c.tsv @@ plainto_tsquery('simple', $1)
		ORDER BY score DESC
		LIMIT $3`, query, kbIDs, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRanked(rows)
}

type rowScanner interface {
	Next() bool
	Scan(dest ...any) error
	Err() error
}

func scanRanked(rows rowScanner) ([]Ranked, error) {
	var out []Ranked
	for rows.Next() {
		var h Hit
		var score float64
		if err := rows.Scan(&h.ChunkID, &h.DocID, &h.ChunkIndex, &h.Content, &h.Title, &h.Source, &h.KBID, &score); err != nil {
			return nil, err
		}
		h.Score = score
		out = append(out, Ranked{
			Key:   fmt.Sprintf("%d", h.ChunkID),
			Score: score,
			Hit:   h,
		})
	}
	return out, rows.Err()
}

func vectorLiteral(v []float32) (string, error) {
	if len(v) == 0 {
		return "", fmt.Errorf("empty vector")
	}
	// 预分配缓冲区 + strconv.AppendFloat 零反射序列化（1536 维向量约快 5-10x）
	buf := make([]byte, 0, len(v)*12+2)
	buf = append(buf, '[')
	for i, x := range v {
		if i > 0 {
			buf = append(buf, ',')
		}
		buf = strconv.AppendFloat(buf, float64(x), 'f', 6, 32)
	}
	buf = append(buf, ']')
	return string(buf), nil
}

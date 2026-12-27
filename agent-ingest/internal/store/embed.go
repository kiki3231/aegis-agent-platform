package store

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/agent-platform/agent-ingest/internal/chunk"
)

func lockDocument(ctx context.Context, tx pgx.Tx, docID int64) error {
	var id int64
	if err := tx.QueryRow(ctx, `SELECT id FROM kb_documents WHERE id = $1 FOR UPDATE`, docID).Scan(&id); err != nil {
		return fmt.Errorf("lock document %d: %w", docID, err)
	}
	return nil
}

// ValidateEmbeddingDimensions 在消费前校验实际向量列，避免配置错误导致消息无限重试。
func (s *Store) ValidateEmbeddingDimensions(ctx context.Context, dimensions int) error {
	if dimensions <= 0 {
		return fmt.Errorf("embedding dimensions must be positive, got %d", dimensions)
	}
	var storedDimensions int
	var typeName string
	if err := s.pool.QueryRow(ctx, `
		SELECT a.atttypmod, t.typname
		FROM pg_catalog.pg_attribute AS a
		JOIN pg_catalog.pg_type AS t ON t.oid = a.atttypid
		WHERE a.attrelid = 'kb_chunks'::regclass AND a.attname = 'embedding' AND NOT a.attisdropped`).Scan(&storedDimensions, &typeName); err != nil {
		return fmt.Errorf("read kb_chunks.embedding dimensions: %w", err)
	}
	if typeName != "vector" {
		return fmt.Errorf("kb_chunks.embedding has type %s, want vector", typeName)
	}
	if storedDimensions > 0 && storedDimensions != dimensions {
		return fmt.Errorf("embedding dimensions=%d differ from kb_chunks.embedding vector(%d)", dimensions, storedDimensions)
	}
	return nil
}

// ChunksNeedingEmbed 返回尚未写入 embedding 的切片（按 chunk_index 排序）。
func (s *Store) ChunksNeedingEmbed(ctx context.Context, docID int64) ([]chunk.Chunk, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, chunk_index, content
		FROM kb_chunks
		WHERE doc_id = $1 AND embedding IS NULL
		ORDER BY chunk_index`, docID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []chunk.Chunk
	for rows.Next() {
		var c chunk.Chunk
		if err := rows.Scan(&c.ID, &c.Index, &c.Content); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// WriteEmbeddings 将向量写入 kb_chunks.embedding（pgvector）。
func (s *Store) WriteEmbeddings(ctx context.Context, docID int64, vectors map[int64][]float32) error {
	if len(vectors) == 0 {
		return nil
	}
	const batchSize = 32
	batches := make([]*pgx.Batch, 0, (len(vectors)+batchSize-1)/batchSize)
	for id, vec := range vectors {
		lit, err := vectorLiteral(vec)
		if err != nil {
			return fmt.Errorf("chunk %d: %w", id, err)
		}
		if len(batches) == 0 || batches[len(batches)-1].Len() == batchSize {
			batches = append(batches, &pgx.Batch{})
		}
		batches[len(batches)-1].Queue(`UPDATE kb_chunks SET embedding = $1::vector WHERE doc_id = $2 AND id = $3`, lit, docID, id)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := lockDocument(ctx, tx, docID); err != nil {
		return err
	}

	for _, batch := range batches {
		if err := executeEmbeddingBatch(ctx, tx, docID, batch); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func executeEmbeddingBatch(ctx context.Context, tx pgx.Tx, docID int64, batch *pgx.Batch) error {
	results := tx.SendBatch(ctx, batch)
	defer results.Close()
	for range batch.Len() {
		tag, err := results.Exec()
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return fmt.Errorf("stale chunk for document %d", docID)
		}
	}
	return results.Close()
}

// CompleteDocument 仅在当前切片均有向量时，原子完成文档与 DOC_CHUNKED Outbox。
func (s *Store) CompleteDocument(ctx context.Context, docID int64) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := lockDocument(ctx, tx, docID); err != nil {
		return err
	}
	var total, embedded int
	if err := tx.QueryRow(ctx, `SELECT count(*), count(embedding) FROM kb_chunks WHERE doc_id = $1`, docID).Scan(&total, &embedded); err != nil {
		return err
	}
	if total == 0 || embedded != total {
		return fmt.Errorf("document %d has incomplete embeddings", docID)
	}
	if _, err := tx.Exec(ctx, `UPDATE kb_documents SET status = 'done' WHERE id = $1`, docID); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		UPDATE outbox_events
		SET status = 'PUBLISHED', published_at = now()
		WHERE aggregate_type = $1
		  AND aggregate_id = $2
		  AND event_type = $3
		  AND status = 'PENDING'`,
		AggregateKBDocument, fmt.Sprintf("%d", docID), EventDocChunked)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func vectorLiteral(v []float32) (string, error) {
	if len(v) == 0 {
		return "", fmt.Errorf("empty vector")
	}
	var b strings.Builder
	b.Grow(len(v)*12 + 2)
	b.WriteByte('[')
	var number [64]byte
	for i, x := range v {
		if i > 0 {
			b.WriteByte(',')
		}
		// 足够精度；避免科学计数法歧义
		b.Write(strconv.AppendFloat(number[:0], float64(x), 'f', 8, 32))
	}
	b.WriteByte(']')
	return b.String(), nil
}

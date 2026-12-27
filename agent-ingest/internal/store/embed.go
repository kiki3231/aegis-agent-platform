package store

import (
	"context"
	"fmt"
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
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := lockDocument(ctx, tx, docID); err != nil {
		return err
	}

	for id, vec := range vectors {
		lit, err := vectorLiteral(vec)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `
			UPDATE kb_chunks
			SET embedding = $1::vector
			WHERE doc_id = $2 AND id = $3`, lit, docID, id)
		if err != nil {
			return fmt.Errorf("chunk %d: %w", id, err)
		}
		if tag.RowsAffected() == 0 {
			return fmt.Errorf("stale chunk %d for document %d", id, docID)
		}
	}
	return tx.Commit(ctx)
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
	b.WriteByte('[')
	for i, x := range v {
		if i > 0 {
			b.WriteByte(',')
		}
		// 足够精度；避免科学计数法歧义
		fmt.Fprintf(&b, "%.8f", x)
	}
	b.WriteByte(']')
	return b.String(), nil
}

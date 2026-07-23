package store

import (
	"context"
	"fmt"
	"strings"

	"github.com/agent-platform/agent-ingest/internal/chunk"
)

// ChunksNeedingEmbed 返回尚未写入 embedding 的切片（按 chunk_index 排序）。
func (s *Store) ChunksNeedingEmbed(ctx context.Context, docID int64) ([]chunk.Chunk, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT chunk_index, content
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
		if err := rows.Scan(&c.Index, &c.Content); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// WriteEmbeddings 将向量写入 kb_chunks.embedding（pgvector）。
func (s *Store) WriteEmbeddings(ctx context.Context, docID int64, vectors map[int][]float32) error {
	if len(vectors) == 0 {
		return nil
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	for idx, vec := range vectors {
		lit, err := vectorLiteral(vec)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `
			UPDATE kb_chunks
			SET embedding = $1::vector
			WHERE doc_id = $2 AND chunk_index = $3`, lit, docID, idx)
		if err != nil {
			return fmt.Errorf("chunk %d: %w", idx, err)
		}
		if tag.RowsAffected() == 0 {
			return fmt.Errorf("chunk %d not found for doc %d", idx, docID)
		}
	}
	return tx.Commit(ctx)
}

// MarkDocumentDone 文档向量化完成。
func (s *Store) MarkDocumentDone(ctx context.Context, docID int64) error {
	_, err := s.pool.Exec(ctx, `UPDATE kb_documents SET status = 'done' WHERE id = $1`, docID)
	return err
}

// MarkDocChunkedPublished 将 DOC_CHUNKED Outbox 标为 PUBLISHED（Embedding 已落库）。
func (s *Store) MarkDocChunkedPublished(ctx context.Context, docID int64) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE outbox_events
		SET status = 'PUBLISHED', published_at = now()
		WHERE aggregate_type = $1
		  AND aggregate_id = $2
		  AND event_type = $3
		  AND status = 'PENDING'`,
		AggregateKBDocument, fmt.Sprintf("%d", docID), EventDocChunked)
	return err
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

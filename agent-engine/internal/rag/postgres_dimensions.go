package rag

import (
	"context"
	"fmt"
)

// ValidateEmbeddingDimensions 在提供检索前校验嵌入模型与实际向量列的维度。
func (s *PostgresStore) ValidateEmbeddingDimensions(ctx context.Context, dimensions int) error {
	if dimensions <= 0 {
		return fmt.Errorf("embedding dimensions must be positive, got %d", dimensions)
	}
	var storedDimensions int
	if err := s.pool.QueryRow(ctx, `
		SELECT atttypmod FROM pg_catalog.pg_attribute
		WHERE attrelid = 'kb_chunks'::regclass AND attname = 'embedding' AND NOT attisdropped`).Scan(&storedDimensions); err != nil {
		return fmt.Errorf("read kb_chunks.embedding dimensions: %w", err)
	}
	if storedDimensions > 0 && storedDimensions != dimensions {
		return fmt.Errorf("embedding dimensions=%d differ from kb_chunks.embedding vector(%d)", dimensions, storedDimensions)
	}
	return nil
}

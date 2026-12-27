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

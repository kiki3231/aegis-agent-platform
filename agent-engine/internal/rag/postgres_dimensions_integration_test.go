//go:build integration

package rag

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestPostgresStoreValidatesEmbeddingDimensions(t *testing.T) {
	dsn := os.Getenv("RAG_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Fatal("set RAG_TEST_POSTGRES_DSN to an isolated PostgreSQL with pgvector")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	schema := fmt.Sprintf("aegis_rag_dimensions_%d", time.Now().UnixNano())
	identifier := pgx.Identifier{schema}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+identifier); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		if _, err := admin.Exec(cleanupCtx, "DROP SCHEMA "+identifier+" CASCADE"); err != nil {
			t.Errorf("clean isolated dimension test schema: %v", err)
		}
	}()
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema + ",public"
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := pool.Exec(ctx, "CREATE TABLE kb_chunks(id bigserial PRIMARY KEY, embedding vector(1536))"); err != nil {
		t.Fatal(err)
	}
	store := NewPostgresStore(pool)
	if err := store.ValidateEmbeddingDimensions(ctx, 1536); err != nil {
		t.Fatal(err)
	}
	for _, dimensions := range []int{8, 0, -1} {
		if err := store.ValidateEmbeddingDimensions(ctx, dimensions); err == nil {
			t.Errorf("accepted dimensions=%d for vector(1536)", dimensions)
		}
	}
	if _, err := pool.Exec(ctx, "ALTER TABLE kb_chunks ALTER COLUMN embedding TYPE vector(3)"); err != nil {
		t.Fatal(err)
	}
	if err := store.ValidateEmbeddingDimensions(ctx, 3); err != nil {
		t.Fatal(err)
	}
	if err := store.ValidateEmbeddingDimensions(ctx, 1536); err == nil {
		t.Error("accepted default dimensions for custom vector(3)")
	}
	if _, err := pool.Exec(ctx, "ALTER TABLE kb_chunks ALTER COLUMN embedding TYPE vector"); err != nil {
		t.Fatal(err)
	}
	if err := store.ValidateEmbeddingDimensions(ctx, 1536); err != nil {
		t.Fatalf("unconstrained vector rejected positive dimensions: %v", err)
	}
	if _, err := pool.Exec(ctx, "ALTER TABLE kb_chunks ALTER COLUMN embedding TYPE text USING embedding::text"); err != nil {
		t.Fatal(err)
	}
	if err := store.ValidateEmbeddingDimensions(ctx, 1536); err == nil {
		t.Error("text embedding column accepted")
	}
	if _, err := pool.Exec(ctx, "ALTER TABLE kb_chunks DROP COLUMN embedding"); err != nil {
		t.Fatal(err)
	}
	if err := store.ValidateEmbeddingDimensions(ctx, 1536); err == nil {
		t.Error("missing embedding column accepted")
	}
}

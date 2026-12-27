//go:build integration

package main

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestEngineStartupRejectsEmbeddingDimensionMismatch(t *testing.T) {
	dsn := os.Getenv("RAG_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Fatal("set RAG_TEST_POSTGRES_DSN to an isolated PostgreSQL with pgvector")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	schema := fmt.Sprintf("aegis_engine_startup_%d", time.Now().UnixNano())
	identifier := pgx.Identifier{schema}.Sanitize()
	if _, err := pool.Exec(ctx, "CREATE SCHEMA "+identifier); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		if _, err := pool.Exec(cleanupCtx, "DROP SCHEMA "+identifier+" CASCADE"); err != nil {
			t.Errorf("clean isolated startup schema: %v", err)
		}
	}()
	if _, err := pool.Exec(ctx, "CREATE TABLE "+identifier+".kb_chunks(id bigserial PRIMARY KEY, embedding vector(3))"); err != nil {
		t.Fatal(err)
	}
	configureEngineStartupTest(t)
	if parsed, err := url.Parse(dsn); err == nil && (parsed.Scheme == "postgres" || parsed.Scheme == "postgresql") {
		query := parsed.Query()
		query.Set("search_path", schema+",public")
		parsed.RawQuery = query.Encode()
		dsn = parsed.String()
	} else {
		dsn += " search_path=" + schema + ",public"
	}
	t.Setenv("POSTGRES_DSN", dsn)
	t.Setenv("EMBED_MODE", "mock")
	t.Setenv("EMBED_DIMS", "8")
	output := runFailingEngineStartup(t)
	if !strings.Contains(output, "rag_embedding_dimensions") || !strings.Contains(output, "vector(3)") {
		t.Fatalf("startup did not reject the configured dimensions against its isolated schema:\n%s", output)
	}
	if strings.Contains(output, "engine_start") {
		t.Fatalf("engine started with incompatible embeddings:\n%s", output)
	}
}

//go:build integration

package main

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestIngestProcessExitSemantics(t *testing.T) {
	dsn := os.Getenv("INGEST_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Fatal("set INGEST_TEST_POSTGRES_DSN to an isolated PostgreSQL with pgvector")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	schema := fmt.Sprintf("aegis_ingest_exit_%d", time.Now().UnixNano())
	identifier := pgx.Identifier{schema}.Sanitize()
	if _, err := pool.Exec(ctx, "CREATE SCHEMA "+identifier); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		if _, err := pool.Exec(cleanup, "DROP SCHEMA "+identifier+" CASCADE"); err != nil {
			t.Error(err)
		}
	}()
	if _, err := pool.Exec(ctx, "CREATE TABLE "+identifier+".kb_chunks(id bigserial PRIMARY KEY, embedding vector(1536))"); err != nil {
		t.Fatal(err)
	}
	if parsed, err := url.Parse(dsn); err == nil && (parsed.Scheme == "postgres" || parsed.Scheme == "postgresql") {
		query := parsed.Query()
		query.Set("search_path", schema+",public")
		parsed.RawQuery = query.Encode()
		dsn = parsed.String()
	} else {
		dsn += " search_path=" + schema + ",public"
	}
	for name, value := range map[string]string{"POSTGRES_DSN": dsn, "EMBED_MODE": "mock", "EMBED_DIMS": "1536", "KAFKA_BROKERS": "127.0.0.1:1", "METRICS_ADDR": "127.0.0.1:0"} {
		t.Setenv(name, value)
	}
	t.Run("dimension_mismatch", func(t *testing.T) {
		t.Setenv("EMBED_DIMS", "3")
		output := failingIngestProcess(t)
		if !strings.Contains(output, "embedding_schema") || strings.Contains(output, "ingest_start") {
			t.Fatalf("dimension mismatch was not rejected before startup:\n%s", output)
		}
	})
	t.Run("runtime_listener_failure", func(t *testing.T) {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer listener.Close()
		t.Setenv("METRICS_ADDR", listener.Addr().String())
		output := failingIngestProcess(t)
		if !strings.Contains(output, "ingest_http") || !strings.Contains(output, "ingest_exit") {
			t.Fatalf("listener failure did not reach the process exit:\n%s", output)
		}
	})
	t.Run("normal_cancellation", func(t *testing.T) {
		output, err := ingestProcess(t, "cancel")
		if err != nil || !strings.Contains(output, "ingest_shutdown") {
			t.Fatalf("normal cancellation did not exit zero: %v\n%s", err, output)
		}
	})
}

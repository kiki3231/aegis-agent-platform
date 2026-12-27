package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/agent-platform/agent-ingest/internal/config"
	"github.com/agent-platform/agent-ingest/internal/consumer"
	"github.com/agent-platform/agent-ingest/internal/embed"
	"github.com/agent-platform/agent-ingest/internal/ingest"
	"github.com/agent-platform/agent-ingest/internal/store"
)

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))
	cfg := config.Load()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pool, err := pgxpool.New(ctx, cfg.PostgresDSN)
	if err != nil {
		slog.Error("postgres_connect", "err", err)
		os.Exit(1)
	}
	defer pool.Close()
	if err := pool.Ping(ctx); err != nil {
		slog.Error("postgres_ping", "err", err, "hint", "请确认已执行 data/migrations/004_rag_ingest_inbox.sql")
		os.Exit(1)
	}

	st := store.New(pool)
	embedder, err := embed.NewFromConfig(cfg, slog.Default())
	if err != nil {
		slog.Error("embed_client", "err", err)
		os.Exit(1)
	}
	if err := st.ValidateEmbeddingDimensions(ctx, embedder.Dims()); err != nil {
		slog.Error("embedding_schema", "err", err)
		os.Exit(1)
	}
	pipe := &ingest.Pipeline{
		Store:    st,
		Embedder: embedder,
		Topic:    cfg.KafkaTopic,
		MaxRunes: cfg.ChunkMaxRunes,
		Log:      slog.Default(),
	}

	brokers := consumer.SplitBrokers(cfg.KafkaBrokers)
	if len(brokers) == 0 {
		slog.Error("kafka_brokers_empty")
		os.Exit(1)
	}
	runner := consumer.NewRunner(consumer.Config{
		Brokers: brokers,
		Topic:   cfg.KafkaTopic,
		GroupID: cfg.KafkaGroup,
		MaxWait: cfg.ConsumerMaxWait,
	}, pipe, slog.Default())
	defer runner.Close()

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	httpSrv := &http.Server{Addr: cfg.MetricsAddr, Handler: mux}
	go func() {
		slog.Info("ingest_http", "addr", cfg.MetricsAddr)
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("ingest_http", "err", err)
		}
	}()

	slog.Info("ingest_start",
		"brokers", cfg.KafkaBrokers,
		"topic", cfg.KafkaTopic,
		"group", cfg.KafkaGroup,
		"chunk_max_runes", cfg.ChunkMaxRunes,
		"embed", embedder.Name())

	runErr := make(chan error, 1)
	go func() { runErr <- runner.Run(ctx) }()

	select {
	case <-ctx.Done():
		slog.Info("ingest_shutdown")
	case err := <-runErr:
		if err != nil && err != context.Canceled {
			slog.Error("ingest_run", "err", err)
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	_ = httpSrv.Shutdown(shutdownCtx)
	// 给 runner 一点时间退出
	select {
	case <-runErr:
	case <-time.After(2 * time.Second):
	}
}

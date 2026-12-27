package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/agent-platform/agent-ingest/internal/config"
	"github.com/agent-platform/agent-ingest/internal/consumer"
	"github.com/agent-platform/agent-ingest/internal/embed"
	"github.com/agent-platform/agent-ingest/internal/ingest"
	"github.com/agent-platform/agent-ingest/internal/store"
)

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil && !errors.Is(err, context.Canceled) {
		slog.Error("ingest_exit", "err", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	cfg := config.Load()
	ctx, cancelRun := context.WithCancel(ctx)
	defer cancelRun()

	pool, err := pgxpool.New(ctx, cfg.PostgresDSN)
	if err != nil {
		return fmt.Errorf("postgres_connect: %w", err)
	}
	defer pool.Close()
	if err := pool.Ping(ctx); err != nil {
		return fmt.Errorf("postgres_ping: %w", err)
	}

	st := store.New(pool)
	embedder, err := embed.NewFromConfig(cfg, slog.Default())
	if err != nil {
		return fmt.Errorf("embed_client: %w", err)
	}
	if err := st.ValidateEmbeddingDimensions(ctx, embedder.Dims()); err != nil {
		return fmt.Errorf("embedding_schema: %w", err)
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
		return errors.New("kafka_brokers_empty")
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
	defer httpSrv.Close()
	httpErrors := make(chan error, 1)
	go func() {
		slog.Info("ingest_http", "addr", cfg.MetricsAddr)
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			httpErrors <- err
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

	result, runnerFinished := waitForTermination(ctx, runErr, httpErrors)
	if ctx.Err() != nil {
		slog.Info("ingest_shutdown")
	}
	cancelRun()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := httpSrv.Shutdown(shutdownCtx); err != nil && result == nil {
		result = fmt.Errorf("ingest_http_shutdown: %w", err)
	}
	if !runnerFinished {
		select {
		case err := <-runErr:
			if err != nil && !errors.Is(err, context.Canceled) && result == nil {
				result = fmt.Errorf("ingest_run: %w", err)
			}
		case <-shutdownCtx.Done():
			if result == nil {
				result = fmt.Errorf("ingest_shutdown: %w", shutdownCtx.Err())
			}
		}
	}
	return result
}

func waitForTermination(ctx context.Context, runErrors, httpErrors <-chan error) (error, bool) {
	select {
	case <-ctx.Done():
		return nil, false
	case err := <-runErrors:
		if err != nil && !errors.Is(err, context.Canceled) {
			return fmt.Errorf("ingest_run: %w", err), true
		}
		return nil, true
	case err := <-httpErrors:
		return fmt.Errorf("ingest_http: %w", err), false
	}
}

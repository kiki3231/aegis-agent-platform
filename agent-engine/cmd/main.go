package main

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"google.golang.org/grpc"

	"github.com/agent-platform/agent-engine/api/agentpb"
	agentrt "github.com/agent-platform/agent-engine/internal/agent"
	"github.com/agent-platform/agent-engine/internal/config"
	"github.com/agent-platform/agent-engine/internal/health"
	"github.com/agent-platform/agent-engine/internal/lease"
	"github.com/agent-platform/agent-engine/internal/llm"
	"github.com/agent-platform/agent-engine/internal/planner"
	"github.com/agent-platform/agent-engine/internal/recovery"
	"github.com/agent-platform/agent-engine/internal/runstore"
	"github.com/agent-platform/agent-engine/internal/server"
	"github.com/agent-platform/agent-engine/internal/store"
	"github.com/agent-platform/agent-engine/internal/tool"
	"github.com/agent-platform/agent-engine/internal/tool/builtin"
	"github.com/agent-platform/agent-engine/internal/tool/etcdstore"
	"github.com/agent-platform/agent-engine/internal/toolinv"
)

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))
	cfg := config.Load()

	var llmClient llm.Client
	if cfg.LLMAPIKey != "" && cfg.LLMBaseURL != "" {
		llmClient = llm.NewOpenAIClient(cfg.LLMBaseURL, cfg.LLMAPIKey)
		slog.Info("llm_client", "mode", "openai-compatible", "base_url", cfg.LLMBaseURL, "model", cfg.LLMModel)
	} else {
		llmClient = llm.NewMockClient()
		slog.Warn("llm_client", "mode", "mock", "hint", "未配置 LLM_API_KEY，使用 Mock LLM")
	}

	leaseMgr, err := lease.NewRedisManager(cfg.RedisAddr)
	if err != nil {
		slog.Error("lease_manager", "err", err, "hint", "Redis 不可用，拒绝无锁执行")
		os.Exit(1)
	}
	defer leaseMgr.Close()
	ownerID := cfg.EngineOwnerID
	if ownerID == "" {
		ownerID = "engine-" + uuid.NewString()[:8]
	}
	slog.Info("lease_manager", "mode", "redis", "addr", cfg.RedisAddr, "ttl", cfg.LeaseTTL, "owner", ownerID)

	var resultStore planner.ResultStore
	if rs, err := store.NewRedisResultStore(cfg.RedisAddr); err == nil {
		resultStore = rs
		slog.Info("result_store", "mode", "redis", "addr", cfg.RedisAddr)
	} else {
		resultStore = planner.NewMemoryResultStore()
		slog.Warn("result_store", "mode", "memory", "redis_err", err)
	}

	registry := tool.NewRegistry()
	if err := registry.RegisterBuiltins(map[string]tool.Handler{
		"calculator":   builtin.Calculator,
		"http_request": builtin.HTTPRequest,
	}, tool.BuiltinDefinitions()); err != nil {
		slog.Error("register_builtins", "err", err)
		os.Exit(1)
	}

	etcdCtx, etcdCancel := context.WithCancel(context.Background())
	defer etcdCancel()
	if watcher, err := etcdstore.NewWatcher([]string{cfg.EtcdAddr}, registry); err == nil {
		go func() {
			if err := watcher.Start(etcdCtx); err != nil && etcdCtx.Err() == nil {
				slog.Warn("etcd_watch_stopped", "err", err)
			}
		}()
		defer watcher.Close()
		slog.Info("etcd_watcher", "addr", cfg.EtcdAddr)
	} else {
		slog.Warn("etcd_watcher_skip", "err", err)
	}

	var runs runstore.Store = runstore.NewMemoryStore()
	var invStore toolinv.Store = toolinv.NewMemoryStore()
	if cfg.PostgresDSN != "" {
		pgCtx, pgCancel := context.WithTimeout(context.Background(), 5*time.Second)
		if pg, err := runstore.NewPostgresStore(pgCtx, cfg.PostgresDSN); err == nil {
			runs = pg
			invStore = toolinv.NewPostgresStoreFromPool(pg.Pool())
			slog.Info("run_store", "mode", "postgres")
			slog.Info("toolinv_store", "mode", "postgres")
			defer pg.Close()
		} else {
			slog.Warn("run_store", "mode", "memory", "postgres_err", err)
			slog.Warn("toolinv_store", "mode", "memory", "hint", "与 run_store 一并降级")
		}
		pgCancel()
	}

	var toolDedup toolinv.Deduper
	if d, err := toolinv.NewRedisDeduperAddr(cfg.RedisAddr); err == nil {
		toolDedup = d
		defer d.Close()
		slog.Info("tool_dedup", "mode", "redis", "addr", cfg.RedisAddr)
	} else {
		slog.Warn("tool_dedup", "mode", "unavailable", "err", err,
			"hint", "副作用工具将 fail-closed；只读工具仍可审计")
	}

	executor := tool.NewExecutor(tool.LogAuditor{}, cfg.ToolTimeout)
	executor.SetTracker(toolinv.NewTracker(invStore, toolDedup))
	ctxMgr := planner.NewContextManager(cfg.ContextBudget, cfg.TokenBudgetRate, resultStore)
	confirmHub := planner.NewConfirmHub()
	loop := planner.NewReactLoop(llmClient, executor, ctxMgr, confirmHub)
	runner := agentrt.NewRunner(registry, loop, cfg.LLMModel, cfg.AgentTimeout, cfg.ConfirmTimeout)
	sessions := agentrt.NewSessionManager()

	gate := health.NewGate(leaseMgr)
	mux := http.NewServeMux()
	mux.Handle("/metrics", promhttp.Handler())
	gate.Register(mux)
	httpSrv := &http.Server{Addr: cfg.MetricsAddr, Handler: mux}
	go func() {
		slog.Info("http_listen", "addr", cfg.MetricsAddr, "paths", "/metrics,/healthz,/readyz")
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("http_server", "err", err)
		}
	}()

	scanCtx, scanCancel := context.WithCancel(context.Background())
	defer scanCancel()
	go (&recovery.Scanner{
		Runs: runs, Leases: leaseMgr, OwnerID: ownerID,
		StaleAge: cfg.LeaseTTL, Interval: 10 * time.Second, LeaseTTL: 5 * time.Second,
	}).Run(scanCtx)

	lis, err := net.Listen("tcp", cfg.GRPCAddr)
	if err != nil {
		slog.Error("listen", "addr", cfg.GRPCAddr, "err", err)
		os.Exit(1)
	}
	grpcServer := grpc.NewServer()
	agentpb.RegisterAgentEngineServer(grpcServer, server.NewEngineServerWith(server.EngineDeps{
		Runner:     runner,
		Sessions:   sessions,
		ConfirmHub: confirmHub,
		Runs:       runs,
		Leases:     leaseMgr,
		OwnerID:    ownerID,
		LeaseTTL:   cfg.LeaseTTL,
	}))

	go func() {
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
		<-sig
		slog.Info("shutting_down")
		gate.SetReady(false)
		scanCancel()
		etcdCancel()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutdownCtx)
		grpcServer.GracefulStop()
	}()

	slog.Info("engine_start", "grpc", cfg.GRPCAddr, "owner", ownerID)
	if err := grpcServer.Serve(lis); err != nil {
		slog.Error("serve", "err", err)
		os.Exit(1)
	}
}

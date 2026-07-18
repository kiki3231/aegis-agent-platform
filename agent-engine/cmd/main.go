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
	"github.com/agent-platform/agent-engine/internal/lease"
	"github.com/agent-platform/agent-engine/internal/llm"
	"github.com/agent-platform/agent-engine/internal/planner"
	"github.com/agent-platform/agent-engine/internal/runstore"
	"github.com/agent-platform/agent-engine/internal/server"
	"github.com/agent-platform/agent-engine/internal/store"
	"github.com/agent-platform/agent-engine/internal/tool"
	"github.com/agent-platform/agent-engine/internal/tool/builtin"
	"github.com/agent-platform/agent-engine/internal/tool/etcdstore"
)

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))
	cfg := config.Load()

	// ---- LLM client ----
	// TODO(用户手动填写): 设置环境变量 LLM_BASE_URL / LLM_API_KEY / LLM_MODEL 后
	// 自动使用真实模型；未配置时降级 Mock LLM（可跑通全流程但回答是模拟的）。
	var llmClient llm.Client
	if cfg.LLMAPIKey != "" && cfg.LLMBaseURL != "" {
		llmClient = llm.NewOpenAIClient(cfg.LLMBaseURL, cfg.LLMAPIKey)
		slog.Info("llm_client", "mode", "openai-compatible", "base_url", cfg.LLMBaseURL, "model", cfg.LLMModel)
	} else {
		llmClient = llm.NewMockClient()
		slog.Warn("llm_client", "mode", "mock", "hint", "未配置 LLM_API_KEY，使用 Mock LLM")
	}

	// ---- run owner lease：Redis 必填，不可用则 fail-closed（拒绝启动无锁执行面）----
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

	// ---- 工具结果外置存储：Redis 优先，失败降级内存（与 lease 分离）----
	var resultStore planner.ResultStore
	if rs, err := store.NewRedisResultStore(cfg.RedisAddr); err == nil {
		resultStore = rs
		slog.Info("result_store", "mode", "redis", "addr", cfg.RedisAddr)
	} else {
		resultStore = planner.NewMemoryResultStore()
		slog.Warn("result_store", "mode", "memory", "redis_err", err)
	}

	// ---- 工具注册表 + 内置工具 ----
	registry := tool.NewRegistry()
	if err := registry.RegisterBuiltins(map[string]tool.Handler{
		"calculator":   builtin.Calculator,
		"http_request": builtin.HTTPRequest,
	}, tool.BuiltinDefinitions()); err != nil {
		slog.Error("register_builtins", "err", err)
		os.Exit(1)
	}

	// ---- etcd 工具动态发现（阶段4）----
	// etcd 不可用时降级：仅内置工具可用，见 tips/etcd-setup.md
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

	// ---- 运行持久化：PostgreSQL 优先，失败降级内存（单测与本地无库场景）----
	var runs runstore.Store = runstore.NewMemoryStore()
	if cfg.PostgresDSN != "" {
		pgCtx, pgCancel := context.WithTimeout(context.Background(), 5*time.Second)
		if pg, err := runstore.NewPostgresStore(pgCtx, cfg.PostgresDSN); err == nil {
			runs = pg
			slog.Info("run_store", "mode", "postgres")
			defer pg.Close()
		} else {
			slog.Warn("run_store", "mode", "memory", "postgres_err", err)
		}
		pgCancel()
	}

	// ---- 核心组件装配 ----
	executor := tool.NewExecutor(tool.LogAuditor{}, cfg.ToolTimeout)
	ctxMgr := planner.NewContextManager(cfg.ContextBudget, cfg.TokenBudgetRate, resultStore)
	confirmHub := planner.NewConfirmHub()
	loop := planner.NewReactLoop(llmClient, executor, ctxMgr, confirmHub)
	runner := agentrt.NewRunner(registry, loop, cfg.LLMModel, cfg.AgentTimeout, cfg.ConfirmTimeout)
	sessions := agentrt.NewSessionManager()

	// ---- Prometheus metrics ----
	go func() {
		mux := http.NewServeMux()
		mux.Handle("/metrics", promhttp.Handler())
		slog.Info("metrics_listen", "addr", cfg.MetricsAddr)
		if err := http.ListenAndServe(cfg.MetricsAddr, mux); err != nil {
			slog.Error("metrics_server", "err", err)
		}
	}()

	// ---- gRPC server ----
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
		grpcServer.GracefulStop()
	}()

	slog.Info("engine_start", "grpc", cfg.GRPCAddr, "owner", ownerID)
	if err := grpcServer.Serve(lis); err != nil {
		slog.Error("serve", "err", err)
		os.Exit(1)
	}
}

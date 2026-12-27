package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"google.golang.org/grpc"

	"github.com/agent-platform/agent-engine/api/agentpb"
	agentrt "github.com/agent-platform/agent-engine/internal/agent"
	"github.com/agent-platform/agent-engine/internal/config"
	"github.com/agent-platform/agent-engine/internal/controlbus"
	"github.com/agent-platform/agent-engine/internal/eventq"
	"github.com/agent-platform/agent-engine/internal/grpctls"
	"github.com/agent-platform/agent-engine/internal/health"
	"github.com/agent-platform/agent-engine/internal/lease"
	"github.com/agent-platform/agent-engine/internal/llm"
	_ "github.com/agent-platform/agent-engine/internal/metrics" // register prometheus collectors
	"github.com/agent-platform/agent-engine/internal/otelx"
	"github.com/agent-platform/agent-engine/internal/planner"
	"github.com/agent-platform/agent-engine/internal/rag"
	"github.com/agent-platform/agent-engine/internal/ratelimit"
	"github.com/agent-platform/agent-engine/internal/recovery"
	"github.com/agent-platform/agent-engine/internal/runstore"
	"github.com/agent-platform/agent-engine/internal/server"
	"github.com/agent-platform/agent-engine/internal/store"
	"github.com/agent-platform/agent-engine/internal/tool"
	"github.com/agent-platform/agent-engine/internal/tool/builtin"
	"github.com/agent-platform/agent-engine/internal/tool/etcdstore"
	toolmcp "github.com/agent-platform/agent-engine/internal/tool/mcp"
	"github.com/agent-platform/agent-engine/internal/toolinv"
)

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))
	cfg := config.Load()

	otelCtx, otelCancel := context.WithTimeout(context.Background(), 10*time.Second)
	otelProvider, err := otelx.Init(otelCtx)
	otelCancel()
	if err != nil {
		slog.Error("otel_init", "err", err)
		os.Exit(1)
	}
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), otelx.ShutdownTimeout)
		defer cancel()
		if err := otelProvider.Shutdown(shutdownCtx); err != nil {
			slog.Warn("otel_shutdown", "err", err)
		}
	}()

	var llmClient llm.Client
	if cfg.LLMAPIKey != "" && cfg.LLMBaseURL != "" {
		llmClient = llm.WithResilience(llm.NewOpenAIClient(cfg.LLMBaseURL, cfg.LLMAPIKey), llm.DefaultResilienceConfig())
		slog.Info("llm_client", "mode", "openai-compatible", "base_url", cfg.LLMBaseURL, "model", cfg.LLMModel,
			"resilience", "backoff+circuit")
	} else {
		llmClient = llm.NewMockClient()
		slog.Warn("llm_client", "mode", "mock", "hint", "未配置 LLM_API_KEY，使用 Mock LLM")
	}

	// 共享单个调优后的 Redis 连接池（lease / ratelimit / resultStore / toolDedup / controlbus 复用）
	sharedRedis, err := store.NewSharedRedisClient(cfg.RedisAddr)
	if err != nil {
		slog.Error("redis_pool", "err", err, "hint", "Redis 不可用，拒绝无锁执行")
		os.Exit(1)
	}
	defer sharedRedis.Close()

	leaseMgr := lease.NewRedisManagerFromClient(sharedRedis)
	ownerID := cfg.EngineOwnerID
	if ownerID == "" {
		ownerID = "engine-" + uuid.NewString()[:8]
	}
	slog.Info("lease_manager", "mode", "redis-shared-pool", "addr", cfg.RedisAddr, "ttl", cfg.LeaseTTL, "owner", ownerID)

	var limiter ratelimit.Limiter = ratelimit.NopLimiter{}
	if cfg.RateLimitEnabled {
		rlCfg := ratelimit.Config{
			Global: cfg.RateLimitGlobal,
			User:   cfg.RateLimitUser,
			Agent:  cfg.RateLimitAgent,
			Model:  cfg.RateLimitModel,
			Window: cfg.RateLimitWindow,
		}
		limiter = ratelimit.NewRedisLimiterFromClient(sharedRedis, rlCfg)
		slog.Info("rate_limiter", "mode", "redis-single-rtt",
			"global", rlCfg.Global, "user", rlCfg.User, "agent", rlCfg.Agent, "model", rlCfg.Model,
			"window", rlCfg.Window.String())
	} else {
		slog.Warn("rate_limiter", "mode", "disabled")
	}

	resultStore := store.NewRedisResultStoreFromClient(sharedRedis)
	slog.Info("result_store", "mode", "redis-shared-pool", "addr", cfg.RedisAddr)

	registry := tool.NewRegistry()
	builtinHandlers := map[string]tool.Handler{
		"calculator":   builtin.Calculator,
		"http_request": builtin.HTTPRequest,
	}

	// 阶段 5：MCP Manager + etcd 目录 watch（动态 Attach/Detach，无需重启 Engine）
	mcpMgr := toolmcp.NewManager(registry)
	defer func() {
		if err := mcpMgr.Close(); err != nil {
			slog.Warn("mcp_manager_close", "err", err)
		}
	}()
	slog.Info("mcp_manager", "status", "ready", "sdk", "modelcontextprotocol/go-sdk@v1.6.1",
		"transports", "stdio+streamable-http", "catalog", "/agent-platform/mcp-servers/")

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
	if mcpWatch, err := toolmcp.NewCatalogWatcher([]string{cfg.EtcdAddr}, mcpMgr); err == nil {
		go func() {
			if err := mcpWatch.Start(etcdCtx); err != nil && etcdCtx.Err() == nil {
				slog.Warn("mcp_etcd_watch_stopped", "err", err)
			}
		}()
		defer mcpWatch.Close()
		slog.Info("mcp_etcd_watcher", "addr", cfg.EtcdAddr, "prefix", "/agent-platform/mcp-servers/")
	} else {
		slog.Warn("mcp_etcd_watcher_skip", "err", err)
	}

	var runs runstore.OwnedStore = runstore.NewMemoryStore()
	var invStore toolinv.Store = toolinv.NewMemoryStore()
	var ragStore rag.Store = rag.NewMemoryStore()
	var pgChecker health.Checker
	if cfg.PostgresDSN != "" {
		pgCtx, pgCancel := context.WithTimeout(context.Background(), 5*time.Second)
		pg, err := runstore.NewPostgresStore(pgCtx, cfg.PostgresDSN)
		pgCancel()
		if err != nil {
			slog.Error("run_store_init", "err", err, "hint", "配置的 PostgreSQL 不可用，拒绝降级为非持久化运行")
			os.Exit(1)
		}
		runs = pg
		pgChecker = pg.Pool()
		invStore = toolinv.NewPostgresStoreFromPool(pg.Pool())
		ragStore = rag.NewPostgresStore(pg.Pool())
		slog.Info("run_store", "mode", "postgres")
		slog.Info("toolinv_store", "mode", "postgres")
		slog.Info("rag_store", "mode", "postgres")
		defer pg.Close()
	}

	ragEmbed, err := newRAGEmbedder(cfg)
	if err != nil {
		slog.Error("rag_embedder_init", "err", err)
		os.Exit(1)
	}
	if postgresRAG, ok := ragStore.(*rag.PostgresStore); ok {
		validateCtx, validateCancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := postgresRAG.ValidateEmbeddingDimensions(validateCtx, ragEmbed.Dims())
		validateCancel()
		if err != nil {
			slog.Error("rag_embedding_dimensions", "err", err)
			os.Exit(1)
		}
	}
	builtinHandlers["rag_search"] = builtin.NewRAGSearch(&rag.Service{Store: ragStore, Embedder: ragEmbed})
	if err := registry.RegisterBuiltins(builtinHandlers, tool.BuiltinDefinitions()); err != nil {
		slog.Error("register_builtins", "err", err)
		os.Exit(1)
	}

	toolDedup := toolinv.NewRedisDeduper(sharedRedis)
	slog.Info("tool_dedup", "mode", "redis-shared-pool", "addr", cfg.RedisAddr)

	ctrlBus := controlbus.NewRedisBus(sharedRedis)

	executor := tool.NewExecutor(tool.LogAuditor{}, cfg.ToolTimeout)
	executor.SetTracker(toolinv.NewTracker(invStore, toolDedup))
	ctxMgr := planner.NewContextManager(cfg.ContextBudget, cfg.TokenBudgetRate, resultStore)
	confirmHub := planner.NewConfirmHub()
	loop := planner.NewReactLoop(llmClient, executor, ctxMgr, confirmHub)
	runner := agentrt.NewRunnerWith(registry, loop, agentrt.RunnerOptions{
		DefaultModel:         cfg.LLMModel,
		AgentTimeout:         cfg.AgentTimeout,
		MultiAgentTimeout:    cfg.MultiAgentTimeout,
		ConfirmTimeout:       cfg.ConfirmTimeout,
		TokenBudgetLimit:     cfg.SupervisorTokenLimit,
		MaxConcurrentWorkers: cfg.MaxConcurrentWorkers,
	})
	sessions := agentrt.NewSessionManager()

	gate := health.NewGate(leaseMgr)
	if pgChecker != nil {
		gate.AddChecker("postgres", pgChecker)
	}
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
	go ctrlBus.Subscribe(scanCtx, func(sid string) {
		sessions.Cancel(sid)
	}, func(m controlbus.ConfirmMsg) {
		confirmHub.Resolve(m.SessionID, m.CallID, planner.ConfirmDecision{
			Approved: m.Approved,
			Reason:   m.Reason,
		})
	})
	slog.Info("control_bus", "mode", "redis-pubsub", "channels", "aegis:ctrl:cancel,aegis:ctrl:confirm")
	go (&recovery.Scanner{
		Runs: runs, Leases: leaseMgr, OwnerID: ownerID,
		StaleAge: cfg.LeaseTTL, Interval: 10 * time.Second, LeaseTTL: cfg.LeaseTTL,
		Resumer: &recovery.Resumer{
			Runs: runs, Leases: leaseMgr, Runner: runner,
			ParseDefinition: server.DefinitionFromSnapshot,
		},
	}).Run(scanCtx)

	lis, err := net.Listen("tcp", cfg.GRPCAddr)
	if err != nil {
		slog.Error("listen", "addr", cfg.GRPCAddr, "err", err)
		os.Exit(1)
	}
	tlsOpt, err := grpctls.ServerCredentials(grpctls.Config{
		Enabled:      cfg.GRPCTLSEnabled,
		CertFile:     cfg.GRPCTLSCertFile,
		KeyFile:      cfg.GRPCTLSKeyFile,
		ClientCAFile: cfg.GRPCTLSClientCAFile,
	})
	if err != nil {
		slog.Error("grpc_tls", "err", err)
		os.Exit(1)
	}
	if cfg.GRPCTLSEnabled {
		slog.Info("grpc_tls", "enabled", true, "cert", cfg.GRPCTLSCertFile)
	} else {
		slog.Info("grpc_tls", "enabled", false, "hint", "set GRPC_TLS_ENABLED=true and cert paths; see deploy/certs/README.md")
	}
	grpcServer := grpc.NewServer(tlsOpt)
	agentpb.RegisterAgentEngineServer(grpcServer, server.NewEngineServerWith(server.EngineDeps{
		Runner:      runner,
		Sessions:    sessions,
		ConfirmHub:  confirmHub,
		Runs:        runs,
		Leases:      leaseMgr,
		Limiter:     limiter,
		OwnerID:     ownerID,
		LeaseTTL:    cfg.LeaseTTL,
		QueueSize:   cfg.EventQueueSize,
		QueuePolicy: eventq.Policy(cfg.EventQueuePolicy),
		ControlBus:  ctrlBus,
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

func newRAGEmbedder(cfg *config.Config) (rag.Embedder, error) {
	mode := strings.ToLower(strings.TrimSpace(cfg.EmbedMode))
	if mode == "" || mode == "auto" {
		if cfg.EmbedAPIKey != "" && cfg.EmbedBaseURL != "" {
			mode = "openai"
		} else {
			mode = "mock"
		}
	}
	switch mode {
	case "openai":
		if cfg.EmbedAPIKey == "" || cfg.EmbedBaseURL == "" {
			return nil, fmt.Errorf("EMBED_MODE=openai 需要 EMBED_BASE_URL 与 EMBED_API_KEY")
		}
		slog.Info("rag_embedder", "mode", "openai", "model", cfg.EmbedModel, "dims", cfg.EmbedDims)
		return rag.NewOpenAIEmbedder(cfg.EmbedBaseURL, cfg.EmbedAPIKey, cfg.EmbedModel, cfg.EmbedDims), nil
	case "mock":
		slog.Warn("rag_embedder", "mode", "mock", "dims", cfg.EmbedDims,
			"hint", "使用确定性 Mock 查询向量（仅联调）")
		return rag.NewMockEmbedder(cfg.EmbedDims), nil
	default:
		return nil, fmt.Errorf("unknown EMBED_MODE %q (auto|openai|mock)", mode)
	}
}

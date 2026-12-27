package config

import (
	"os"
	"strconv"
	"time"
)

// Config 引擎全局配置，全部通过环境变量注入（容器友好）。
type Config struct {
	GRPCAddr    string // gRPC 监听地址
	MetricsAddr string // Prometheus /metrics 监听地址

	// 内部 gRPC TLS（可选）。证书路径仅为引用，PEM 不入库。默认关闭（本地明文联调）。
	GRPCTLSEnabled      bool
	GRPCTLSCertFile     string
	GRPCTLSKeyFile      string
	GRPCTLSClientCAFile string

	// ===================================================================
	// TODO(用户手动填写): LLM 接入配置
	// 需要一个 OpenAI 兼容、支持 function calling 的模型服务，例如：
	//   DeepSeek:  LLM_BASE_URL=https://api.deepseek.com/v1  LLM_MODEL=deepseek-chat
	//   通义千问:   LLM_BASE_URL=https://dashscope.aliyuncs.com/compatible-mode/v1  LLM_MODEL=qwen-plus
	//   OpenAI:    LLM_BASE_URL=https://api.openai.com/v1    LLM_MODEL=gpt-4o-mini
	// API Key 通过环境变量 LLM_API_KEY 注入，不要写进代码/仓库。
	// 未配置 LLM_API_KEY 时引擎自动降级为 Mock LLM（用于无 Key 联调）。
	// ===================================================================
	LLMBaseURL string
	LLMAPIKey  string
	LLMModel   string // 默认模型，Agent 定义里可覆盖

	RedisAddr   string
	PostgresDSN string
	EtcdAddr    string

	EngineOwnerID string        // 本实例 owner 标识（lease）
	LeaseTTL      time.Duration // run owner 租约 TTL

	AgentTimeout      time.Duration // 单 Agent 全局超时
	MultiAgentTimeout time.Duration // 多 Agent 全局超时
	ToolTimeout       time.Duration // 单工具默认超时
	ConfirmTimeout    time.Duration // 危险工具人工确认等待超时

	MaxIterations        int     // ReAct 循环默认上限
	ContextBudget        int     // 上下文 token 预算
	TokenBudgetRate      float64 // 触发压缩的预算占比
	SupervisorTokenLimit int     // Supervisor 共享 token 硬限；<=0 仅跟踪
	MaxConcurrentWorkers int     // Supervisor 最大并发 Worker；<=0 默认 3

	// 四级限流（全局/用户/Agent/模型）；关闭时 Nop。Redis 不可用且启用时 fail-closed。
	RateLimitEnabled bool
	RateLimitGlobal  int
	RateLimitUser    int
	RateLimitAgent   int
	RateLimitModel   int
	RateLimitWindow  time.Duration

	// 有界事件队列
	EventQueueSize   int
	EventQueuePolicy string // drop_tokens | fail_fast

	// RAG 查询向量化（与 agent-ingest 共用 EMBED_*；无 Key 时 Mock，仅联调）
	EmbedMode    string
	EmbedBaseURL string
	EmbedAPIKey  string
	EmbedModel   string
	EmbedDims    int
}

func Load() *Config {
	return &Config{
		GRPCAddr:    getEnv("GRPC_ADDR", ":50051"),
		MetricsAddr: getEnv("METRICS_ADDR", ":9091"),

		GRPCTLSEnabled:      getEnv("GRPC_TLS_ENABLED", "false") == "true",
		GRPCTLSCertFile:     getEnv("GRPC_TLS_CERT_FILE", ""),
		GRPCTLSKeyFile:      getEnv("GRPC_TLS_KEY_FILE", ""),
		GRPCTLSClientCAFile: getEnv("GRPC_TLS_CLIENT_CA_FILE", ""),

		LLMBaseURL: getEnv("LLM_BASE_URL", ""), // TODO(用户手动填写): 见上方说明
		LLMAPIKey:  getEnv("LLM_API_KEY", ""),  // TODO(用户手动填写): 见上方说明
		LLMModel:   getEnv("LLM_MODEL", "deepseek-chat"),

		RedisAddr:   getEnv("REDIS_ADDR", "localhost:6380"),
		PostgresDSN: getEnv("POSTGRES_DSN", "postgres://agent:agent123@localhost:5433/agent_platform?sslmode=disable"),
		EtcdAddr:    getEnv("ETCD_ADDR", "localhost:2379"),

		EngineOwnerID: getEnv("ENGINE_OWNER_ID", ""),
		LeaseTTL:      getDuration("LEASE_TTL", 30*time.Second),

		AgentTimeout:      getDuration("AGENT_TIMEOUT", 60*time.Second),
		MultiAgentTimeout: getDuration("MULTI_AGENT_TIMEOUT", 120*time.Second),
		ToolTimeout:       getDuration("TOOL_TIMEOUT", 10*time.Second),
		ConfirmTimeout:    getDuration("CONFIRM_TIMEOUT", 60*time.Second),

		MaxIterations:        getInt("MAX_ITERATIONS", 10),
		ContextBudget:        getInt("CONTEXT_BUDGET", 24000),
		TokenBudgetRate:      0.7,
		SupervisorTokenLimit: getInt("SUPERVISOR_TOKEN_LIMIT", 100000),
		MaxConcurrentWorkers: getInt("MAX_CONCURRENT_WORKERS", 3),

		RateLimitEnabled: getEnv("RATE_LIMIT_ENABLED", "true") == "true",
		RateLimitGlobal:  getInt("RATE_LIMIT_GLOBAL", 100),
		RateLimitUser:    getInt("RATE_LIMIT_USER", 20),
		RateLimitAgent:   getInt("RATE_LIMIT_AGENT", 40),
		RateLimitModel:   getInt("RATE_LIMIT_MODEL", 30),
		RateLimitWindow:  getDuration("RATE_LIMIT_WINDOW", time.Minute),

		EventQueueSize:   getInt("EVENT_QUEUE_SIZE", 64),
		EventQueuePolicy: getEnv("EVENT_QUEUE_POLICY", "drop_tokens"),

		EmbedMode:    getEnv("EMBED_MODE", ""),
		EmbedBaseURL: getEnv("EMBED_BASE_URL", ""),
		EmbedAPIKey:  getEnv("EMBED_API_KEY", ""),
		EmbedModel:   getEnv("EMBED_MODEL", "text-embedding-3-small"),
		EmbedDims:    getInt("EMBED_DIMS", 1536),
	}
}

func getEnv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func getInt(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func getDuration(key string, def time.Duration) time.Duration {
	if v := os.Getenv(key); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
	}
	return def
}

package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// 业务指标（阶段 4 观测闭环）。低基数标签；禁止 run_id/session_id。
// Grafana 见 deploy/grafana/；不宣称未实测的压测/RTO。

var (
	RateLimitRejected = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "aegis_rate_limit_rejected_total",
		Help: "Chat requests rejected by four-level rate limiter",
	}, []string{"dimension"})

	EventQueueDropped = promauto.NewCounter(prometheus.CounterOpts{
		Name: "aegis_event_queue_dropped_total",
		Help: "Non-critical events dropped due to slow consumer (e.g. token)",
	})

	EventQueueRejected = promauto.NewCounter(prometheus.CounterOpts{
		Name: "aegis_event_queue_slow_consumer_total",
		Help: "Critical event enqueue failures (slow consumer fail-fast)",
	})

	AgentRuns = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "aegis_agent_runs_total",
		Help: "Agent run terminal outcomes",
	}, []string{"result"})

	LLMCalls = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "aegis_llm_calls_total",
		Help: "LLM calls by result",
	}, []string{"result"})

	ToolCalls = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "aegis_tool_calls_total",
		Help: "Tool calls by result",
	}, []string{"result"})

	AgentRunDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "aegis_agent_run_duration_seconds",
		Help:    "Wall time of one agent.run",
		Buckets: []float64{0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60},
	}, []string{"result"})

	LLMCallDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "aegis_llm_call_duration_seconds",
		Help:    "Wall time of one llm.call",
		Buckets: []float64{0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30},
	}, []string{"result"})

	ToolCallDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "aegis_tool_call_duration_seconds",
		Help:    "Wall time of one tool.call",
		Buckets: []float64{0.01, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10},
	}, []string{"result"})

	FirstEventLatency = promauto.NewHistogram(prometheus.HistogramOpts{
		Name:    "aegis_first_event_latency_seconds",
		Help:    "Chat accept to first SSE/gRPC event sent to client",
		Buckets: []float64{0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5},
	})

	TokensTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "aegis_tokens_total",
		Help: "Accumulated LLM tokens by type",
	}, []string{"type"}) // prompt | completion

	ReactIterations = promauto.NewHistogram(prometheus.HistogramOpts{
		Name:    "aegis_react_iterations",
		Help:    "ReAct iterations per completed run",
		Buckets: []float64{1, 2, 3, 4, 5, 8, 10, 15, 20},
	})

	SessionsActive = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "aegis_sessions_active",
		Help: "In-flight Chat RPCs on this engine instance",
	})

	// —— R0 可信度：落库失败不得静默 ——
	EventPersistFailed = promauto.NewCounter(prometheus.CounterOpts{
		Name: "aegis_event_persist_failed_total",
		Help: "AppendEvent failures; event was not sent to client",
	})

	CheckpointPersistFailed = promauto.NewCounter(prometheus.CounterOpts{
		Name: "aegis_checkpoint_persist_failed_total",
		Help: "Checkpoint Save failures (non-fencing storage errors)",
	})

	RecoveryResumed = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "aegis_recovery_resumed_total",
		Help: "Background recovery resume attempts by result",
	}, []string{"result"}) // ok|error|skipped

	// —— 阶段 5 MCP ——
	MCPAttachTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "aegis_mcp_attach_total",
		Help: "MCP server attach attempts by result",
	}, []string{"transport", "result"}) // result: ok|error

	MCPDetachTotal = promauto.NewCounter(prometheus.CounterOpts{
		Name: "aegis_mcp_detach_total",
		Help: "MCP server detach operations",
	})

	MCPRestartTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "aegis_mcp_restart_total",
		Help: "MCP stdio restart attempts by result",
	}, []string{"result"}) // ok|error

	MCPCircuitOpenTotal = promauto.NewCounter(prometheus.CounterOpts{
		Name: "aegis_mcp_circuit_open_total",
		Help: "Times an MCP server circuit opened",
	})

	MCPHealthCheckTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "aegis_mcp_health_check_total",
		Help: "MCP health checks by result",
	}, []string{"result"}) // ok|error

	MCPServers = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "aegis_mcp_servers",
		Help: "Attached MCP servers by observed state",
	}, []string{"state"}) // healthy|unhealthy|restarting|circuit_open
)

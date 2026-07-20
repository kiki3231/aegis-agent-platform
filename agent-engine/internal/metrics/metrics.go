package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// 业务指标骨架（阶段 4 第二批）。Grafana 仪表盘见 deploy/grafana/；
// 不宣称已完成全量 EvalOps 闭环。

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
)

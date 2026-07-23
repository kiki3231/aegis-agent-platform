package otelx

import (
	"context"
	"strings"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

const TracerName = "aegis.agent-engine"

// 标准 span 名。配置 OTEL_EXPORTER_OTLP_ENDPOINT 后经 Collector→Tempo 可查；
// 未配置时为 noop。闭环验收见 deploy/grafana/README.md。
const (
	SpanAgentRun  = "agent.run"
	SpanLLMCall   = "llm.call"
	SpanToolCall  = "tool.call"
	SpanRAGSearch = "rag.search"
)

// Start 创建子 span。属性不得包含 API Key / Token / 工具敏感参数原文。
func Start(ctx context.Context, name string, attrs ...attribute.KeyValue) (context.Context, trace.Span) {
	return otel.Tracer(TracerName).Start(ctx, name, trace.WithAttributes(sanitize(attrs)...))
}

func End(span trace.Span, err error) {
	if span == nil {
		return
	}
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, redact(err.Error()))
	} else {
		span.SetStatus(codes.Ok, "")
	}
	span.End()
}

func sanitize(attrs []attribute.KeyValue) []attribute.KeyValue {
	out := make([]attribute.KeyValue, 0, len(attrs))
	for _, a := range attrs {
		k := string(a.Key)
		lk := strings.ToLower(k)
		if strings.Contains(lk, "key") || strings.Contains(lk, "token") ||
			strings.Contains(lk, "authorization") || strings.Contains(lk, "secret") ||
			strings.Contains(lk, "password") {
			continue
		}
		if a.Value.Type() == attribute.STRING {
			v := a.Value.AsString()
			if looksSecret(v) {
				continue
			}
		}
		out = append(out, a)
	}
	return out
}

func looksSecret(v string) bool {
	lv := strings.ToLower(strings.TrimSpace(v))
	return strings.HasPrefix(lv, "sk-") || strings.HasPrefix(lv, "bearer ")
}

func redact(s string) string {
	if looksSecret(s) {
		return "[redacted]"
	}
	if len(s) > 256 {
		return s[:256] + "…"
	}
	return s
}

// RAGSearchPlaceholder 已弃用：阶段 6 由 rag_search 工具创建真实 rag.search span。
// 保留函数以免旧测试编译失败。
func RAGSearchPlaceholder(ctx context.Context, kbID string) {
	_, span := Start(ctx, SpanRAGSearch, attribute.String("kb.id", kbID), attribute.Bool("rag.placeholder", true))
	End(span, nil)
}

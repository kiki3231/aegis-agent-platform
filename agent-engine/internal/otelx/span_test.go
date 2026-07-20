package otelx

import (
	"context"
	"testing"

	"go.opentelemetry.io/otel/attribute"
)

func TestSanitizeDropsSecrets(t *testing.T) {
	attrs := sanitize([]attribute.KeyValue{
		attribute.String("llm.model", "deepseek-chat"),
		attribute.String("api_key", "sk-secret"),
		attribute.String("authorization", "Bearer abc"),
		attribute.String("tool.args", "sk-live-xxxxxxxxxxxxxxxxxxxxxxxxxxxx"),
	})
	if len(attrs) != 1 || attrs[0].Value.AsString() != "deepseek-chat" {
		t.Fatalf("attrs=%v", attrs)
	}
}

func TestStartNoop(t *testing.T) {
	ctx, span := Start(context.Background(), SpanAgentRun, attribute.String("run.id", "r1"))
	End(span, nil)
	_ = ctx
	RAGSearchPlaceholder(context.Background(), "kb-1")
}

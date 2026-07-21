package otelx

import (
	"context"
	"log/slog"
	"os"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.34.0"
)

// Provider 持有 TracerProvider，便于进程退出时 Flush。
// 未配置 OTEL_EXPORTER_OTLP_ENDPOINT 时保持 noop（本地单测无需 Collector）。
type Provider struct {
	tp *sdktrace.TracerProvider
}

// Init 根据环境变量安装全局 TracerProvider。
// 支持 OTEL_EXPORTER_OTLP_ENDPOINT（host:port，可带 http(s):// 前缀）与 OTEL_SERVICE_NAME。
func Init(ctx context.Context) (*Provider, error) {
	endpoint := strings.TrimSpace(os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"))
	if endpoint == "" {
		slog.Info("otel", "exporter", "noop", "hint", "set OTEL_EXPORTER_OTLP_ENDPOINT to enable OTLP export")
		return &Provider{}, nil
	}
	endpoint = stripScheme(endpoint)

	service := os.Getenv("OTEL_SERVICE_NAME")
	if service == "" {
		service = "agent-engine"
	}

	exp, err := otlptracegrpc.New(ctx,
		otlptracegrpc.WithEndpoint(endpoint),
		otlptracegrpc.WithInsecure(),
	)
	if err != nil {
		return nil, err
	}

	res, err := resource.Merge(
		resource.Default(),
		resource.NewWithAttributes(
			semconv.SchemaURL,
			semconv.ServiceName(service),
		),
	)
	if err != nil {
		return nil, err
	}

	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exp),
		sdktrace.WithResource(res),
	)
	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagation.TraceContext{})
	slog.Info("otel", "exporter", "otlp-grpc", "endpoint", endpoint, "service", service)
	return &Provider{tp: tp}, nil
}

// Shutdown 刷新并关闭 TracerProvider；noop 时无操作。
func (p *Provider) Shutdown(ctx context.Context) error {
	if p == nil || p.tp == nil {
		return nil
	}
	return p.tp.Shutdown(ctx)
}

func stripScheme(endpoint string) string {
	for _, p := range []string{"https://", "http://", "grpc://"} {
		if strings.HasPrefix(strings.ToLower(endpoint), p) {
			return endpoint[len(p):]
		}
	}
	return endpoint
}

// ShutdownTimeout 进程退出时默认等待导出完成的时间。
const ShutdownTimeout = 5 * time.Second

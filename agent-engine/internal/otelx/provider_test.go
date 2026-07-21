package otelx

import (
	"context"
	"testing"
)

func TestInitNoopWithoutEndpoint(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")
	p, err := Init(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestStripScheme(t *testing.T) {
	if got := stripScheme("http://otel-collector:4317"); got != "otel-collector:4317" {
		t.Fatalf("got %q", got)
	}
	if got := stripScheme("otel-collector:4317"); got != "otel-collector:4317" {
		t.Fatalf("got %q", got)
	}
}

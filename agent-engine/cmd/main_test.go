package main

import (
	"context"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
)

func TestEngineStartupProcess(t *testing.T) {
	if os.Getenv("AEGIS_ENGINE_STARTUP_HELPER") != "1" {
		return
	}
	main()
}

func configureEngineStartupTest(t *testing.T) {
	t.Helper()
	redis := miniredis.RunT(t)
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = occupied.Close() })
	for key, value := range map[string]string{
		"AEGIS_ENGINE_STARTUP_HELPER": "1",
		"OTEL_EXPORTER_OTLP_ENDPOINT": "",
		"REDIS_ADDR":                  redis.Addr(),
		"ETCD_ADDR":                   "127.0.0.1:1",
		"GRPC_ADDR":                   occupied.Addr().String(),
		"METRICS_ADDR":                "127.0.0.1:0",
		"LLM_API_KEY":                 "",
		"EMBED_API_KEY":               "",
	} {
		t.Setenv(key, value)
	}
}

func runFailingEngineStartup(t *testing.T) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestEngineStartupProcess$").CombinedOutput()
	if err == nil || ctx.Err() != nil {
		t.Fatalf("startup did not fail promptly: err=%v context=%v output=%s", err, ctx.Err(), output)
	}
	return string(output)
}

func TestEngineRefusesMemoryFallbackWhenPostgresIsConfigured(t *testing.T) {
	configureEngineStartupTest(t)
	unavailable, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	unavailableAddr := unavailable.Addr().String()
	if err := unavailable.Close(); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ name, dsn string }{
		{name: "invalid_dsn", dsn: "postgres://%"},
		{name: "connection_refused", dsn: "postgres://test:test@" + unavailableAddr + "/db?sslmode=disable&connect_timeout=1"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("POSTGRES_DSN", test.dsn)
			output := runFailingEngineStartup(t)
			if strings.Contains(output, "mode=memory") {
				t.Fatalf("configured PostgreSQL failure silently selected memory storage:\n%s", output)
			}
			if strings.Contains(output, "engine_start") {
				t.Fatalf("engine accepted traffic without its configured durable store:\n%s", output)
			}
		})
	}
}

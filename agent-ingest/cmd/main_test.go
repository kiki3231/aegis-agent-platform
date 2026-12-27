package main

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestConsumerFatalErrorReachesProcessBoundary(t *testing.T) {
	want := errors.New("fatal consumer commit failure")
	runErrors := make(chan error, 1)
	runErrors <- want
	err, finished := waitForTermination(context.Background(), runErrors, make(chan error))
	if !errors.Is(err, want) || !finished {
		t.Fatalf("termination error=%v runnerFinished=%v, want fatal error and finished runner", err, finished)
	}
}

func TestNormalCancellationDoesNotBecomeFatal(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err, finished := waitForTermination(ctx, make(chan error), make(chan error))
	if err != nil || finished {
		t.Fatalf("normal cancellation error=%v runnerFinished=%v", err, finished)
	}
}

func TestHTTPFatalErrorReachesProcessBoundary(t *testing.T) {
	want := errors.New("HTTP listen failed")
	httpErrors := make(chan error, 1)
	httpErrors <- want
	err, finished := waitForTermination(context.Background(), make(chan error), httpErrors)
	if !errors.Is(err, want) || finished {
		t.Fatalf("termination error=%v runnerFinished=%v", err, finished)
	}
}

func TestIngestStartupProcess(t *testing.T) {
	switch os.Getenv("AEGIS_INGEST_STARTUP_HELPER") {
	case "1":
		main()
	case "cancel":
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		timer := time.AfterFunc(500*time.Millisecond, cancel)
		defer timer.Stop()
		if err := run(ctx); err != nil && !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	}
}

func ingestProcess(t *testing.T, mode string) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestIngestStartupProcess$")
	command.Env = append(os.Environ(), "AEGIS_INGEST_STARTUP_HELPER="+mode)
	output, err := command.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("ingest must fail with a nonzero exit before timeout: err=%v context=%v output=%s", err, ctx.Err(), output)
	}
	return string(output), err
}

func failingIngestProcess(t *testing.T) string {
	t.Helper()
	output, err := ingestProcess(t, "1")
	if err == nil {
		t.Fatalf("ingest unexpectedly exited zero:\n%s", output)
	}
	return output
}

func TestUnavailablePostgresExitsNonzero(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("POSTGRES_DSN", "postgres://test:test@"+address+"/db?sslmode=disable&connect_timeout=1")
	output := failingIngestProcess(t)
	if !strings.Contains(output, "postgres_ping") || strings.Contains(output, "ingest_start") {
		t.Fatalf("unexpected startup result:\n%s", output)
	}
}

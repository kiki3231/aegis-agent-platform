package mcp

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/agent-platform/agent-engine/internal/tool"
)

func TestAttachStdioCommandTransport(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	binName := "stdio-greeter"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	bin := filepath.Join(t.TempDir(), binName)
	build := exec.Command("go", "build", "-o", bin, "./testdata/stdio-greeter")
	build.Dir = wd
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build greeter: %v\n%s", err, out)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	reg := tool.NewRegistry()
	mgr := NewManager(reg)
	if err := mgr.AttachStdio(ctx, StdioConfig{
		Name:           "local",
		Command:        bin,
		HealthTimeout:  5 * time.Second,
		DefaultTimeout: 5 * time.Second,
	}); err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()

	if err := mgr.Health(ctx, "local"); err != nil {
		t.Fatalf("health: %v", err)
	}
	greet, ok := reg.Get("mcp__local__greet")
	if !ok {
		t.Fatal("expected mcp__local__greet")
	}
	raw, err := greet.Handler(ctx, json.RawMessage(`{"name":"engine"}`))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatal(err)
	}
	if m["greeting"] != "stdio:engine" {
		t.Fatalf("got %v", m)
	}
}

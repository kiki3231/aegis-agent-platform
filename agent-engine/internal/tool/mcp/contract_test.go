package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/agent-platform/agent-engine/internal/tool"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestStreamableHTTPAttachAndCall(t *testing.T) {
	srv := mcpsdk.NewServer(&mcpsdk.Implementation{Name: "http-demo", Version: "v1"}, nil)
	mcpsdk.AddTool(srv, &mcpsdk.Tool{
		Name:        "echo",
		Description: "echo",
		Annotations: &mcpsdk.ToolAnnotations{ReadOnlyHint: true},
	}, func(_ context.Context, _ *mcpsdk.CallToolRequest, in struct {
		Text string `json:"text"`
	}) (*mcpsdk.CallToolResult, struct {
		Echo string `json:"echo"`
	}, error) {
		return nil, struct {
			Echo string `json:"echo"`
		}{Echo: in.Text}, nil
	})

	handler := mcpsdk.NewStreamableHTTPHandler(func(*http.Request) *mcpsdk.Server {
		return srv
	}, &mcpsdk.StreamableHTTPOptions{JSONResponse: true})
	httpSrv := httptest.NewServer(handler)
	defer httpSrv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	reg := tool.NewRegistry()
	mgr := NewManager(reg)
	defer mgr.Close()

	zero := 0
	if err := mgr.AttachHTTP(ctx, HTTPConfig{
		Name:                 "remote",
		Endpoint:             httpSrv.URL,
		HTTPClient:           httpSrv.Client(),
		DisableStandaloneSSE: true,
		MaxRetries:           &zero,
		HealthTimeout:        3 * time.Second,
		DefaultTimeout:       5 * time.Second,
	}); err != nil {
		t.Fatal(err)
	}

	if err := mgr.Health(ctx, "remote"); err != nil {
		t.Fatalf("health: %v", err)
	}
	echo, ok := reg.Get("mcp__remote__echo")
	if !ok {
		t.Fatal("missing mcp__remote__echo")
	}
	out, err := echo.Handler(ctx, json.RawMessage(`{"text":"ok"}`))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatal(err)
	}
	if m["echo"] != "ok" {
		t.Fatalf("got %v", m)
	}
}

func TestConnectHTTPBadEndpointDeterminedError(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	zero := 0
	_, err := ConnectHTTP(ctx, HTTPConfig{
		Name:                 "bad",
		Endpoint:             "http://127.0.0.1:1",
		DisableStandaloneSSE: true,
		MaxRetries:           &zero,
	})
	if err == nil {
		t.Fatal("expected error")
	}
	if !errors.Is(err, ErrProtocolIncompatible) {
		t.Fatalf("want ErrProtocolIncompatible, got %v", err)
	}
}

func TestHTTPServerDownHealthFails(t *testing.T) {
	srv := mcpsdk.NewServer(&mcpsdk.Implementation{Name: "http-demo", Version: "v1"}, nil)
	mcpsdk.AddTool(srv, &mcpsdk.Tool{Name: "ping", Description: "ping", Annotations: &mcpsdk.ToolAnnotations{ReadOnlyHint: true}},
		func(_ context.Context, _ *mcpsdk.CallToolRequest, _ struct{}) (*mcpsdk.CallToolResult, any, error) {
			return &mcpsdk.CallToolResult{Content: []mcpsdk.Content{&mcpsdk.TextContent{Text: "pong"}}}, nil, nil
		})
	handler := mcpsdk.NewStreamableHTTPHandler(func(*http.Request) *mcpsdk.Server { return srv }, &mcpsdk.StreamableHTTPOptions{JSONResponse: true})
	httpSrv := httptest.NewServer(handler)

	ctx := context.Background()
	reg := tool.NewRegistry()
	mgr := NewManager(reg)
	defer mgr.Close()
	zero := 0
	if err := mgr.AttachHTTP(ctx, HTTPConfig{
		Name: "remote", Endpoint: httpSrv.URL, HTTPClient: httpSrv.Client(), DisableStandaloneSSE: true, MaxRetries: &zero,
	}); err != nil {
		t.Fatal(err)
	}
	httpSrv.Close()
	if err := mgr.Health(ctx, "remote"); err == nil {
		t.Fatal("expected health failure after server down")
	}
}

func TestStdioSuperviseCircuitOpen(t *testing.T) {
	bin := buildStdioGreeter(t)
	ctx := context.Background()
	reg := tool.NewRegistry()
	mgr := NewManager(reg)
	defer mgr.Close()

	if err := mgr.AttachStdio(ctx, StdioConfig{
		Name:           "local",
		Command:        bin,
		HealthTimeout:  time.Second,
		DefaultTimeout: 3 * time.Second,
		Supervise:      true,
		Restart: RestartPolicy{
			MaxConsecutiveFailures: 2,
			HealthInterval:         80 * time.Millisecond,
			RestartBackoff:         20 * time.Millisecond,
			OpenTimeout:            -1, // 永久开路直至 Reset
		},
	}); err != nil {
		t.Fatal(err)
	}

	// 破坏命令路径，迫使拉起失败 → 熔断
	m := mgr
	m.mu.Lock()
	ms := m.sessions["local"]
	ms.stdioCfg.Command = filepath.Join(t.TempDir(), "missing-mcp-server")
	_ = ms.session.Close() // 令健康检查失败
	// Close 后 session 标记 closed；监督器会尝试 reconnect
	// 重新打开 closed 标记以便 Health 走底层（已关）仍失败——Close 已设 closed=true
	// 强制走 reconnect：把 closed 的 session 保持，Health 返回已关闭错误
	m.mu.Unlock()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if mgr.State("local") == StateCircuitOpen {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if mgr.State("local") != StateCircuitOpen {
		t.Fatalf("want circuit_open, got %s", mgr.State("local"))
	}

	echo, ok := reg.Get("mcp__local__greet")
	if !ok {
		t.Fatal("tool should remain registered while circuit open")
	}
	_, err := echo.Handler(ctx, json.RawMessage(`{"name":"x"}`))
	if !errors.Is(err, ErrCircuitOpen) {
		t.Fatalf("want ErrCircuitOpen, got %v", err)
	}

	if err := mgr.ResetCircuit("local"); err != nil {
		t.Fatal(err)
	}
	if mgr.State("local") == StateCircuitOpen {
		t.Fatal("circuit should reset")
	}
}

func TestDemoServerStdioContract(t *testing.T) {
	bin := buildDemoServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	reg := tool.NewRegistry()
	mgr := NewManager(reg)
	defer mgr.Close()
	if err := mgr.AttachStdio(ctx, StdioConfig{
		Name: "demo", Command: bin, Args: []string{"-mode", "stdio"},
		HealthTimeout: 5 * time.Second, DefaultTimeout: 5 * time.Second,
	}); err != nil {
		t.Fatal(err)
	}
	add, ok := reg.Get("mcp__demo__add")
	if !ok {
		t.Fatal("expected mcp__demo__add")
	}
	out, err := add.Handler(ctx, json.RawMessage(`{"a":2,"b":3}`))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatal(err)
	}
	if m["sum"] != float64(5) {
		t.Fatalf("sum=%v", m["sum"])
	}
}

func buildStdioGreeter(t *testing.T) string {
	t.Helper()
	return buildGoMain(t, "./testdata/stdio-greeter", "stdio-greeter")
}

func buildDemoServer(t *testing.T) string {
	t.Helper()
	return buildGoMain(t, "../mcp-demo-server", "mcp-demo-server")
}

func buildGoMain(t *testing.T, pkgRel, name string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	bin := filepath.Join(t.TempDir(), name)
	cmd := exec.Command("go", "build", "-o", bin, pkgRel)
	// package under internal/tool/mcp → demo at cmd/mcp-demo-server from module root
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if pkgRel == "../mcp-demo-server" {
		cmd.Dir = filepath.Join(wd, "..", "..", "..") // agent-engine
		cmd.Args = []string{"go", "build", "-o", bin, "./cmd/mcp-demo-server"}
	} else {
		cmd.Dir = wd
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build %s: %v\n%s", pkgRel, err, out)
	}
	return bin
}

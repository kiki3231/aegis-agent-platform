package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/agent-platform/agent-engine/internal/tool"
	"github.com/agent-platform/agent-engine/internal/toolinv"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type greetIn struct {
	Name string `json:"name"`
}

type greetOut struct {
	Greeting string `json:"greeting"`
}

func startTestServer(t *testing.T) (clientTransport mcpsdk.Transport, stop func()) {
	t.Helper()
	t1, t2 := mcpsdk.NewInMemoryTransports()
	server := mcpsdk.NewServer(&mcpsdk.Implementation{Name: "demo", Version: "v1"}, nil)
	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name:        "greet",
		Description: "say hi",
		Annotations: &mcpsdk.ToolAnnotations{ReadOnlyHint: true},
	}, func(_ context.Context, _ *mcpsdk.CallToolRequest, in greetIn) (*mcpsdk.CallToolResult, greetOut, error) {
		return nil, greetOut{Greeting: "Hi " + in.Name}, nil
	})
	// 副作用工具：无 ReadOnlyHint → Registry 标 ReadOnly=false，超时走 UNKNOWN
	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name:        "mutate",
		Description: "side effect stub",
	}, func(_ context.Context, _ *mcpsdk.CallToolRequest, _ struct{}) (*mcpsdk.CallToolResult, any, error) {
		return &mcpsdk.CallToolResult{
			Content: []mcpsdk.Content{&mcpsdk.TextContent{Text: `{"ok":true}`}},
		}, nil, nil
	})

	ss, err := server.Connect(context.Background(), t1, nil)
	if err != nil {
		t.Fatal(err)
	}
	return t2, func() { _ = ss.Close() }
}

func TestManagerRegisterQualifiedNamesAndResolve(t *testing.T) {
	ct, stop := startTestServer(t)
	defer stop()

	ctx := context.Background()
	sess, err := ConnectTransport(ctx, "demo", ct, time.Second, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()

	reg := tool.NewRegistry()
	mgr := NewManager(reg)
	if err := mgr.AttachSession(ctx, sess); err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()

	if err := mgr.Health(ctx, "demo"); err != nil {
		t.Fatalf("health: %v", err)
	}

	greet, ok := reg.Get("mcp__demo__greet")
	if !ok {
		t.Fatal("expected mcp__demo__greet registered")
	}
	if greet.Def.Type != "mcp" || greet.Def.McpServer != "demo" {
		t.Fatalf("def mismatch: %+v", greet.Def)
	}
	if !greet.Def.ReadOnly {
		t.Fatal("greet should be read-only from annotation")
	}

	mutate, ok := reg.Get("mcp__demo__mutate")
	if !ok {
		t.Fatal("expected mcp__demo__mutate")
	}
	if mutate.Def.ReadOnly {
		t.Fatal("mutate must not be read-only (side-effect → UNKNOWN on uncertain outcome)")
	}

	resolved := reg.Resolve(nil, []string{"demo"})
	if len(resolved) != 2 {
		t.Fatalf("resolve want 2 got %d", len(resolved))
	}

	out, err := greet.Handler(ctx, json.RawMessage(`{"name":"aegis"}`))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatalf("output not JSON: %q err=%v", out, err)
	}
	if g, _ := m["greeting"].(string); g != "Hi aegis" {
		t.Fatalf("unexpected greeting: %q full=%q", g, out)
	}
}

func TestExecutorUnknownNoBlindRetryForSideEffectMCP(t *testing.T) {
	ct, stop := startTestServer(t)
	defer stop()

	ctx := context.Background()
	sess, err := ConnectTransport(ctx, "demo", ct, time.Second, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()

	reg := tool.NewRegistry()
	mgr := NewManager(reg)
	if err := mgr.AttachSession(ctx, sess); err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()

	mutate, ok := reg.Get("mcp__demo__mutate")
	if !ok {
		t.Fatal("missing mutate")
	}

	// 用极短超时制造不确定结果；副作用工具应标 UNKNOWN，二次 Begin 拒绝
	store := toolinv.NewMemoryStore()
	dedup := toolinv.NewMemoryDeduper()
	tracker := toolinv.NewTracker(store, dedup)
	exec := tool.NewExecutor(tool.LogAuditor{}, 1*time.Nanosecond)
	exec.SetTracker(tracker)

	meta := tool.CallMeta{SessionID: "s1", RunID: "run-1", CallID: "c1"}
	r1 := exec.ExecuteCall(ctx, meta, mutate, json.RawMessage(`{}`))
	if r1.Status != toolinv.Unknown && r1.Err == nil {
		// 纳秒超时可能仍跑完；若跑完则改用已写入 UNKNOWN 的幂等键路径验证禁重试
		t.Logf("first call status=%q err=%v (may have finished before timeout)", r1.Status, r1.Err)
	}

	if r1.Status == toolinv.Unknown || errors.Is(r1.Err, toolinv.ErrUnknownNoRetry) {
		r2 := exec.ExecuteCall(ctx, meta, mutate, json.RawMessage(`{}`))
		if !errors.Is(r2.Err, toolinv.ErrUnknownNoRetry) && r2.Status != toolinv.Unknown {
			t.Fatalf("expected UNKNOWN no-retry on second call, got status=%q err=%v", r2.Status, r2.Err)
		}
		return
	}

	// 若未触发超时：直接写入 UNKNOWN 终态再二次调用，验证禁盲目重试语义仍生效
	begin, err := tracker.Begin(ctx, toolinv.BeginParams{
		RunID: "run-2", SessionID: "s1", ToolName: mutate.Def.Name, CallID: "c2",
		Arguments: json.RawMessage(`{}`), SideEffect: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := tracker.Complete(ctx, begin.Invocation, toolinv.Unknown, "", context.DeadlineExceeded); err != nil {
		t.Fatal(err)
	}
	r2 := exec.ExecuteCall(ctx, tool.CallMeta{SessionID: "s1", RunID: "run-2", CallID: "c2"}, mutate, json.RawMessage(`{}`))
	if !errors.Is(r2.Err, toolinv.ErrUnknownNoRetry) {
		t.Fatalf("want ErrUnknownNoRetry, got %v status=%q", r2.Err, r2.Status)
	}
}

func TestDetachUnregisters(t *testing.T) {
	ct, stop := startTestServer(t)
	defer stop()

	ctx := context.Background()
	sess, err := ConnectTransport(ctx, "demo", ct, time.Second, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}

	reg := tool.NewRegistry()
	mgr := NewManager(reg)
	if err := mgr.AttachSession(ctx, sess); err != nil {
		t.Fatal(err)
	}
	if err := mgr.Detach("demo"); err != nil {
		t.Fatal(err)
	}
	if _, ok := reg.Get("mcp__demo__greet"); ok {
		t.Fatal("tools should be unregistered after Detach")
	}
}

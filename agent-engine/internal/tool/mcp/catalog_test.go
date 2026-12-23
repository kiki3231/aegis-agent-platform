package mcp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/agent-platform/agent-engine/internal/tool"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestApplySpecHTTPActiveInactive(t *testing.T) {
	srv := mcpsdk.NewServer(&mcpsdk.Implementation{Name: "http-demo", Version: "v1"}, nil)
	mcpsdk.AddTool(srv, &mcpsdk.Tool{
		Name: "echo", Description: "echo", Annotations: &mcpsdk.ToolAnnotations{ReadOnlyHint: true},
	}, func(_ context.Context, _ *mcpsdk.CallToolRequest, in struct {
		Text string `json:"text"`
	}) (*mcpsdk.CallToolResult, struct {
		Echo string `json:"echo"`
	}, error) {
		return nil, struct {
			Echo string `json:"echo"`
		}{Echo: in.Text}, nil
	})
	handler := mcpsdk.NewStreamableHTTPHandler(func(*http.Request) *mcpsdk.Server { return srv }, &mcpsdk.StreamableHTTPOptions{JSONResponse: true})
	httpSrv := httptest.NewServer(handler)
	defer httpSrv.Close()

	origClientFn := defaultHTTPClientFunc
	defaultHTTPClientFunc = func(time.Duration) *http.Client { return httpSrv.Client() }
	t.Cleanup(func() { defaultHTTPClientFunc = origClientFn })

	ctx := context.Background()
	reg := tool.NewRegistry()
	mgr := NewManager(reg)
	defer mgr.Close()

	spec := ServerSpec{
		Name:                 "dyn",
		Transport:            "streamable_http",
		Endpoint:             httpSrv.URL,
		Status:               "active",
		DisableStandaloneSSE: true,
	}
	if err := mgr.ApplySpec(ctx, spec); err != nil {
		t.Fatal(err)
	}
	if _, ok := reg.Get("mcp__dyn__echo"); !ok {
		t.Fatal("expected tool after active apply")
	}

	spec.Status = "inactive"
	if err := mgr.ApplySpec(ctx, spec); err != nil {
		t.Fatal(err)
	}
	if _, ok := reg.Get("mcp__dyn__echo"); ok {
		t.Fatal("tool should be gone after inactive")
	}
	if mgr.State("dyn") != StateDetached {
		t.Fatalf("state=%s", mgr.State("dyn"))
	}
}

func TestApplySpecRejectSSE(t *testing.T) {
	mgr := NewManager(tool.NewRegistry())
	err := mgr.ApplySpec(context.Background(), ServerSpec{
		Name: "legacy", Transport: "sse", Endpoint: "http://127.0.0.1:9", Status: "active",
	})
	if err == nil {
		t.Fatal("expected sse rejection")
	}
}

func TestParseServerSpecFromEtcdPayload(t *testing.T) {
	raw := []byte(`{"name":"demo","transport":"stdio","endpoint":"/bin/mcp","args":["-mode","stdio"],"status":"active","supervise":true}`)
	s, err := ParseServerSpec(raw)
	if err != nil {
		t.Fatal(err)
	}
	if s.Name != "demo" || s.Transport != "stdio" || !s.Supervise || len(s.Args) != 2 {
		t.Fatalf("%+v", s)
	}
}

func TestNameFromMCPKey(t *testing.T) {
	if got := nameFromMCPKey(mcpServerKeyPrefix + "demo"); got != "demo" {
		t.Fatalf("got %q", got)
	}
}

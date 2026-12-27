package planner

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agent-platform/agent-engine/internal/llm"
	"github.com/agent-platform/agent-engine/internal/tool"
)

func TestReactAcceptsConfirmationDuringPublication(t *testing.T) {
	client := &scriptedLLM{steps: []llm.Response{
		{ToolCalls: []llm.ToolCall{{ID: "call", Function: llm.FunctionCall{Name: "calculator", Arguments: `{}`}}}},
		{Content: "42"},
	}}
	loop, hub := newTestLoop(client)
	calculator := calcTool()
	calculator.Def.RequiresConfirmation = true
	var executions atomic.Int32
	calculator.Handler = func(context.Context, json.RawMessage) (string, error) {
		executions.Add(1)
		return "42", nil
	}
	var resolved atomic.Bool
	emitter := EmitterFunc(func(_ context.Context, event Event) error {
		if event.Type == EventConfirmRequest {
			resolved.Store(hub.Resolve(event.SessionID, "call", ConfirmDecision{Approved: true}))
		}
		return nil
	})
	result, err := loop.Run(context.Background(), Options{
		SessionID: "session", Model: "test", MaxIterations: 3, ConfirmTimeout: 20 * time.Millisecond,
	}, []*tool.Tool{calculator}, nil, "calculate", emitter)
	if err != nil {
		t.Fatal(err)
	}
	if !resolved.Load() {
		t.Fatal("confirmation published before its wait registration was ready")
	}
	if executions.Load() != 1 {
		t.Fatalf("tool executions = %d, want 1", executions.Load())
	}
	if result.Answer != "42" {
		t.Fatalf("answer = %q, want 42", result.Answer)
	}
	if hub.Resolve("session", "call", ConfirmDecision{Approved: true}) {
		t.Fatal("completed confirmation remains registered")
	}
}

func TestConfirmHubPublicationFailureCleansRegistration(t *testing.T) {
	hub := NewConfirmHub()
	publishErr := errors.New("publication failed")
	_, err := hub.request(context.Background(), "session", "call", time.Second, func() error { return publishErr })
	if !errors.Is(err, publishErr) {
		t.Fatalf("error = %v, want publication failure", err)
	}
	if hub.Resolve("session", "call", ConfirmDecision{Approved: true}) {
		t.Fatal("failed publication left a pending confirmation")
	}
}

func TestConfirmHubKeepsSessionAndCallIdentifiersDistinct(t *testing.T) {
	hub := NewConfirmHub()
	first, err := hub.request(context.Background(), "a/b", "c", time.Second, func() error {
		second, err := hub.request(context.Background(), "a", "b/c", time.Second, func() error {
			if !hub.Resolve("a/b", "c", ConfirmDecision{Reason: "first"}) {
				t.Fatal("first confirmation missing")
			}
			if !hub.Resolve("a", "b/c", ConfirmDecision{Reason: "second"}) {
				t.Fatal("second confirmation missing")
			}
			return nil
		})
		if err != nil || second.Reason != "second" {
			t.Fatalf("second decision = %+v, error = %v", second, err)
		}
		return nil
	})
	if err != nil || first.Reason != "first" {
		t.Fatalf("first decision = %+v, error = %v", first, err)
	}
}

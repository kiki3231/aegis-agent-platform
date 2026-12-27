package planner

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agent-platform/agent-engine/internal/lease"
	"github.com/agent-platform/agent-engine/internal/llm"
	"github.com/agent-platform/agent-engine/internal/tool"
)

func TestReactOwnershipChecksExternalCallBoundaries(t *testing.T) {
	for _, test := range []struct {
		name                     string
		loseAt                   EventType
		confirm                  bool
		maxIterations, wantCalls int
	}{
		{name: "before_llm", wantCalls: 0, maxIterations: 3},
		{name: "after_confirmation", loseAt: EventConfirmRequest, confirm: true, wantCalls: 1, maxIterations: 3},
		{name: "before_convergence", loseAt: EventToolResult, wantCalls: 1, maxIterations: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			client := &scriptedLLM{steps: []llm.Response{
				{ToolCalls: []llm.ToolCall{{ID: "call", Function: llm.FunctionCall{Name: "calculator", Arguments: `{"expression":"6*7"}`}}}},
				{Content: "42"},
			}}
			loop, hub := newTestLoop(client)
			calculator := calcTool()
			calculator.Def.RequiresConfirmation = test.confirm
			var lost atomic.Bool
			lost.Store(test.loseAt == "")
			emitter := EmitterFunc(func(_ context.Context, event Event) error {
				if event.Type == test.loseAt {
					lost.Store(true)
				}
				if event.Type == EventConfirmRequest {
					if !hub.Resolve(event.SessionID, "call", ConfirmDecision{Approved: true}) {
						t.Error("confirmation registration missing")
					}
				}
				return nil
			})
			result, err := loop.Run(context.Background(), Options{
				SessionID: "session", Model: "test", MaxIterations: test.maxIterations, ConfirmTimeout: time.Second,
				AssertOwnership: func(context.Context) error {
					if lost.Load() {
						return lease.ErrFenced
					}
					return nil
				},
			}, []*tool.Tool{calculator}, nil, "calculate", emitter)
			if !errors.Is(err, lease.ErrFenced) || result != nil {
				t.Fatalf("result=%+v error=%v, want fencing", result, err)
			}
			if client.calls != test.wantCalls {
				t.Fatalf("LLM calls=%d, want %d", client.calls, test.wantCalls)
			}
		})
	}
}

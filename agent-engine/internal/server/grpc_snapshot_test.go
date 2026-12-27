package server

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/agent-platform/agent-engine/api/agentpb"
	"github.com/agent-platform/agent-engine/internal/runstore"
	"google.golang.org/protobuf/encoding/protojson"
)

func TestChatRetryUsesPersistedDefinitionAndMessage(t *testing.T) {
	h := startChatHarness(t)
	ctx := context.Background()
	req := sampleRequest("frozen-request", "frozen-run", 0)
	old := req.GetDefinition()
	old.Model = "original-model"
	old.SystemPrompt = "original-system"
	snapshot, err := protojson.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := h.runs.CreateOrGet(ctx, runstore.CreateParams{ID: req.RunId, RequestID: req.RequestId, SessionID: req.SessionId, AgentID: req.AgentId, DefinitionSnapshot: snapshot, UserMessage: "original-message"}); err != nil {
		t.Fatal(err)
	}
	req.Definition = &agentpb.AgentDefinition{Model: "replacement-model", SystemPrompt: "replacement-system", Mode: "single", MaxIterations: 2}
	req.UserMessage = "replacement-message"
	stream, err := h.client.Chat(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	events := recvAll(t, stream)
	if !hasType(events, agentpb.AgentEvent_DONE) || len(h.llm.requests) != 1 {
		t.Fatalf("events=%v calls=%d", summarizeTypes(events), len(h.llm.requests))
	}
	got := h.llm.requests[0]
	if got.Model != "original-model" {
		t.Fatalf("retry changed model to %q", got.Model)
	}
	var system, user string
	for _, message := range got.Messages {
		if message.Role == "system" {
			system = message.Content
		}
		if message.Role == "user" {
			user = message.Content
		}
	}
	if system != "original-system" || user != "original-message" {
		t.Fatalf("retry changed frozen inputs: system=%q user=%q", system, user)
	}
}

func TestChatRequestIDCannotCrossSessionOrAgent(t *testing.T) {
	for _, field := range []string{"session", "agent"} {
		t.Run(field, func(t *testing.T) {
			h := startChatHarness(t)
			ctx := context.Background()
			req := sampleRequest("bound-request", "bound-run", 0)
			stream, err := h.client.Chat(ctx, req)
			if err != nil {
				t.Fatal(err)
			}
			if !hasType(recvAll(t, stream), agentpb.AgentEvent_DONE) {
				t.Fatal("initial run failed")
			}
			if field == "session" {
				req.SessionId = "other-session"
			} else {
				req.AgentId = "other-agent"
			}
			stream, err = h.client.Chat(ctx, req)
			if err != nil {
				t.Fatal(err)
			}
			events := recvAll(t, stream)
			if len(events) != 1 || events[0].GetType() != agentpb.AgentEvent_ERROR {
				t.Fatalf("cross-boundary replay returned %v", summarizeTypes(events))
			}
			var payload map[string]string
			if err := json.Unmarshal([]byte(events[0].Data), &payload); err != nil || payload["code"] != "REQUEST_CONFLICT" {
				t.Fatalf("payload=%v err=%v", payload, err)
			}
		})
	}
}

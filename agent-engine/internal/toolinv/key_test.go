package toolinv

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestBuildIdempotencyKeyDefault(t *testing.T) {
	key := BuildIdempotencyKey("", KeyParams{
		RunID: "run-1", ToolName: "pay", CallID: "call-9",
		Arguments: json.RawMessage(`{"n":1}`),
	})
	if key != "tool:run-1:pay:call-9" {
		t.Fatalf("got %q", key)
	}
}

func TestBuildIdempotencyKeyTemplate(t *testing.T) {
	key := BuildIdempotencyKey("xfer:{run_id}:{tool}:{args_hash}", KeyParams{
		RunID: "r1", ToolName: "transfer", CallID: "c1",
		Arguments: json.RawMessage(`{"amount":10}`),
	})
	if !strings.HasPrefix(key, "xfer:r1:transfer:") {
		t.Fatalf("got %q", key)
	}
	if strings.Contains(key, "{") {
		t.Fatalf("unexpanded placeholder: %q", key)
	}
}

func TestBuildIdempotencyKeyWithoutCallID(t *testing.T) {
	key := BuildIdempotencyKey("", KeyParams{
		RunID: "run-1", ToolName: "pay",
		Arguments: json.RawMessage(`{"n":1}`),
	})
	if !strings.HasPrefix(key, "tool:run-1:pay:") {
		t.Fatalf("got %q", key)
	}
	parts := strings.Split(key, ":")
	if len(parts) != 4 || parts[3] == "" {
		t.Fatalf("expected args_hash suffix: %q", key)
	}
}

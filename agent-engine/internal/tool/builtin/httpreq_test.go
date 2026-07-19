package builtin

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestHTTPRequestBlocksSSRF(t *testing.T) {
	args, _ := json.Marshal(map[string]string{"url": "http://127.0.0.1/"})
	_, err := HTTPRequest(context.Background(), args)
	if err == nil || !strings.Contains(err.Error(), "禁止") {
		t.Fatalf("expected SSRF block, got %v", err)
	}
}

func TestHTTPRequestRejectsNonGET(t *testing.T) {
	args, _ := json.Marshal(map[string]string{"url": "http://8.8.8.8/", "method": "POST"})
	_, err := HTTPRequest(context.Background(), args)
	if err == nil || !strings.Contains(err.Error(), "仅允许") {
		t.Fatalf("expected method reject, got %v", err)
	}
}

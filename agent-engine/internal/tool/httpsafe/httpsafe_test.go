package httpsafe

import (
	"context"
	"encoding/json"
	"net"
	"strings"
	"testing"
)

func TestIsBlockedIP(t *testing.T) {
	cases := []struct {
		ip      string
		blocked bool
	}{
		{"127.0.0.1", true},
		{"10.0.0.1", true},
		{"192.168.1.1", true},
		{"172.16.0.1", true},
		{"169.254.169.254", true},
		{"100.64.1.1", true},
		{"8.8.8.8", false},
		{"1.1.1.1", false},
	}
	for _, c := range cases {
		ip := net.ParseIP(c.ip)
		if got := IsBlockedIP(ip); got != c.blocked {
			t.Fatalf("%s: blocked=%v want %v", c.ip, got, c.blocked)
		}
	}
}

func TestValidateURLHostLiteral(t *testing.T) {
	_, err := ValidateURLHost(context.Background(), "http://127.0.0.1/x")
	if err == nil {
		t.Fatal("expected block")
	}
	_, err = ValidateURLHost(context.Background(), "http://8.8.8.8/dns")
	if err != nil {
		t.Fatal(err)
	}
}

func TestValidateArgsAgainstSchema(t *testing.T) {
	schema := json.RawMessage(`{
		"type":"object",
		"required":["url"],
		"properties":{"url":{"type":"string"},"n":{"type":"integer"}}
	}`)
	if err := ValidateArgsAgainstSchema(json.RawMessage(`{"url":"http://x"}`), schema); err != nil {
		t.Fatal(err)
	}
	if err := ValidateArgsAgainstSchema(json.RawMessage(`{}`), schema); err == nil {
		t.Fatal("missing required")
	}
	if err := ValidateArgsAgainstSchema(json.RawMessage(`{"url":1}`), schema); err == nil {
		t.Fatal("type mismatch")
	}
	if err := ValidateArgsAgainstSchema(json.RawMessage(`{"url":"x","n":1.5}`), schema); err == nil {
		t.Fatal("integer mismatch")
	}
}

func TestReadLimited(t *testing.T) {
	body, truncated, err := ReadLimited(strings.NewReader(strings.Repeat("a", 100)), 50)
	if err != nil {
		t.Fatal(err)
	}
	if !truncated || len(body) != 50 {
		t.Fatalf("truncated=%v len=%d", truncated, len(body))
	}
}

func TestHostLooksSuspiciousLocalhost(t *testing.T) {
	_, err := ValidateURLHost(context.Background(), "http://localhost/")
	if err == nil {
		t.Fatal("expected localhost block")
	}
}

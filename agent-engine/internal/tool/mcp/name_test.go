package mcp

import "testing"

func TestQualifiedName(t *testing.T) {
	got, err := QualifiedName("demo", "greet")
	if err != nil {
		t.Fatal(err)
	}
	if got != "mcp__demo__greet" {
		t.Fatalf("got %q", got)
	}
	if _, err := QualifiedName("bad__name", "x"); err == nil {
		t.Fatal("expected error for server with __")
	}
	if _, err := QualifiedName("ok", "bad__tool"); err == nil {
		t.Fatal("expected error for tool with __")
	}
}

func TestParseQualifiedName(t *testing.T) {
	s, tool, ok := ParseQualifiedName("mcp__demo__greet")
	if !ok || s != "demo" || tool != "greet" {
		t.Fatalf("parse failed: %q %q %v", s, tool, ok)
	}
	if _, _, ok := ParseQualifiedName("calculator"); ok {
		t.Fatal("builtin name should not parse")
	}
	if _, _, ok := ParseQualifiedName("mcp__only"); ok {
		t.Fatal("incomplete name should not parse")
	}
}

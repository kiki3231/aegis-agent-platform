package main

import (
	"testing"

	"github.com/agent-platform/agent-engine/internal/config"
	"github.com/agent-platform/agent-engine/internal/rag"
)

func TestRAGEmbedderMode(t *testing.T) {
	for _, test := range []struct {
		name, mode, key, base string
		wantOpenAI, wantErr   bool
	}{
		{name: "empty_without_credentials"},
		{name: "empty_with_credentials", key: "test-key", base: "http://example.invalid/v1", wantOpenAI: true},
		{name: "auto_without_credentials", mode: "auto"},
		{name: "auto_with_credentials", mode: "auto", key: "test-key", base: "http://example.invalid/v1", wantOpenAI: true},
		{name: "auto_partial_credentials", mode: "auto", key: "test-key"},
		{name: "explicit_mock_overrides_credentials", mode: "mock", key: "test-key", base: "http://example.invalid/v1"},
		{name: "normalized_mock", mode: "  MoCk  ", key: "test-key", base: "http://example.invalid/v1"},
		{name: "explicit_openai", mode: "openai", key: "test-key", base: "http://example.invalid/v1", wantOpenAI: true},
		{name: "normalized_openai", mode: "  OpEnAi  ", key: "test-key", base: "http://example.invalid/v1", wantOpenAI: true},
		{name: "openai_missing_key", mode: "openai", base: "http://example.invalid/v1", wantErr: true},
		{name: "openai_missing_base", mode: "openai", key: "test-key", wantErr: true},
		{name: "unknown_mode", mode: "invalid", wantErr: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("EMBED_MODE", test.mode)
			t.Setenv("EMBED_API_KEY", test.key)
			t.Setenv("EMBED_BASE_URL", test.base)
			t.Setenv("EMBED_DIMS", "8")
			embedder, err := newRAGEmbedder(config.Load())
			if (err != nil) != test.wantErr {
				t.Fatalf("error = %v, want error %v", err, test.wantErr)
			}
			if err != nil {
				return
			}
			_, openAI := embedder.(*rag.OpenAIEmbedder)
			if openAI != test.wantOpenAI {
				t.Fatalf("embedder = %T, want OpenAI %v", embedder, test.wantOpenAI)
			}
			if embedder.Dims() != 8 {
				t.Fatalf("dims = %d, want 8", embedder.Dims())
			}
		})
	}
}

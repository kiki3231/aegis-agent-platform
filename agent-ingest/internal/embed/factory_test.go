package embed

import (
	"io"
	"log/slog"
	"testing"

	"github.com/agent-platform/agent-ingest/internal/config"
)

func TestNewFromConfigSelectsEmbeddingMode(t *testing.T) {
	for _, tc := range []struct {
		name, mode, base, key, want string
		wantError                   bool
	}{
		{name: "empty without credentials", want: "mock"},
		{name: "empty with credentials", base: "http://embedding.test/v1", key: "test-key", want: "openai:test-model"},
		{name: "auto without credentials", mode: "auto", want: "mock"},
		{name: "auto with credentials", mode: " AUTO ", base: "http://embedding.test/v1", key: "test-key", want: "openai:test-model"},
		{name: "auto needs complete credentials", mode: "auto", key: "test-key", want: "mock"},
		{name: "explicit mock wins", mode: " MOCK ", base: "http://embedding.test/v1", key: "test-key", want: "mock"},
		{name: "explicit openai", mode: " OpenAI ", base: "http://embedding.test/v1", key: "test-key", want: "openai:test-model"},
		{name: "openai missing base", mode: "openai", key: "test-key", wantError: true},
		{name: "openai missing key", mode: "openai", base: "http://embedding.test/v1", wantError: true},
		{name: "unknown mode", mode: "surprise", wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &config.Config{EmbedMode: tc.mode, EmbedBaseURL: tc.base, EmbedAPIKey: tc.key, EmbedModel: "test-model", EmbedDims: 1536, EmbedBatchSize: 32}
			client, err := NewFromConfig(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
			if tc.wantError {
				if err == nil {
					t.Fatal("invalid embedding mode configuration accepted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if client.Name() != tc.want || client.Dims() != 1536 {
				t.Fatalf("client=%s dims=%d, want %s/1536", client.Name(), client.Dims(), tc.want)
			}
		})
	}
}

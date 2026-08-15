package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func sseBody(deltas ...string) string {
	var b strings.Builder
	for _, d := range deltas {
		payload, _ := json.Marshal(map[string]any{
			"choices": []map[string]any{
				{"delta": map[string]any{"content": d}},
			},
		})
		b.WriteString("data: ")
		b.Write(payload)
		b.WriteByte('\n')
	}
	b.WriteString("data: [DONE]\n")
	return b.String()
}

func TestConsumeStreamAggregatesTokens(t *testing.T) {
	body := sseBody("你", "好", "世界")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)

	c := NewOpenAIClient(srv.URL, "test-key")
	var got []string
	resp, err := c.Chat(context.Background(), Request{Model: "m", Messages: []Message{{Role: "user", Content: "hi"}}}, func(ch StreamChunk) {
		got = append(got, ch.ContentDelta)
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Content != "你好世界" {
		t.Fatalf("aggregated content=%q", resp.Content)
	}
	if strings.Join(got, "") != "你好世界" {
		t.Fatalf("chunks=%v", got)
	}
}

func consumeStreamOld(r io.Reader, onChunk func(StreamChunk)) (*Response, error) {
	out := &Response{}
	var sb strings.Builder
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			break
		}
		var chunk chatCompletionChunk
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}
		if len(chunk.Choices) == 0 {
			continue
		}
		delta := chunk.Choices[0].Delta
		if delta.Content != "" {
			sb.WriteString(delta.Content)
			onChunk(StreamChunk{ContentDelta: delta.Content})
		}
	}
	out.Content = sb.String()
	return out, scanner.Err()
}

func sseFrames(n int, delta string) []byte {
	var b strings.Builder
	for i := 0; i < n; i++ {
		payload, _ := json.Marshal(map[string]any{
			"choices": []map[string]any{
				{"delta": map[string]any{"content": delta}},
			},
		})
		b.WriteString("data: ")
		b.Write(payload)
		b.WriteByte('\n')
	}
	b.WriteString("data: [DONE]\n")
	return []byte(b.String())
}

func BenchmarkConsumeStreamOld(b *testing.B) {
	raw := sseFrames(64, strings.Repeat("字", 8))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = consumeStreamOld(bytes.NewReader(raw), func(StreamChunk) {})
	}
}

func BenchmarkConsumeStreamNew(b *testing.B) {
	raw := sseFrames(64, strings.Repeat("字", 8))
	c := &openaiClient{}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = c.consumeStream(bytes.NewReader(raw), func(StreamChunk) {})
	}
}

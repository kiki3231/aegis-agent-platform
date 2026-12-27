package llm

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOpenAIStreamRequiresCompletionAndPropagatesErrors(t *testing.T) {
	text := "data: {\"choices\":[{\"delta\":{\"content\":\"answer\"},\"finish_reason\":null}]}\n\n"
	finish := "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n"
	usage := "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":3,\"completion_tokens\":2,\"total_tokens\":5}}\n\n"
	done := "data: [DONE]\n\n"
	apiError := "data: {\"error\":{\"message\":\"quota exceeded\",\"type\":\"insufficient_quota\"}}\n\n"
	for _, test := range []struct {
		name, body, errorContains string
		wantUnexpectedEOF         bool
		wantUsage                 int
	}{
		{name: "done_marker", body: text + done},
		{name: "finish_reason_without_done", body: text + finish},
		{name: "finish_reason_then_usage_without_done", body: text + finish + usage, wantUsage: 5},
		{name: "complete_with_usage", body: text + finish + usage + done, wantUsage: 5},
		{name: "truncated_text", body: text, wantUnexpectedEOF: true},
		{name: "truncated_tool_call", body: "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call\",\"function\":{\"name\":\"calculator\",\"arguments\":\"{\\\"expression\\\":\"}}]}}]}\n\n", wantUnexpectedEOF: true},
		{name: "empty_stream", wantUnexpectedEOF: true},
		{name: "error_before_output", body: apiError + done, errorContains: "quota exceeded"},
		{name: "error_after_output", body: text + apiError + done, errorContains: "quota exceeded"},
		{name: "error_after_finish", body: text + finish + apiError + done, errorContains: "quota exceeded"},
		{name: "malformed_frame", body: text + "data: {invalid}\n\n" + done, errorContains: "decode stream"},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, test.body)
			}))
			defer server.Close()
			client := NewOpenAIClient(server.URL, "test-key")
			var chunks strings.Builder
			response, err := client.Chat(context.Background(), Request{Model: "test"}, func(chunk StreamChunk) { chunks.WriteString(chunk.ContentDelta) })
			if test.wantUnexpectedEOF {
				if !errors.Is(err, io.ErrUnexpectedEOF) || response != nil {
					t.Fatalf("response=%+v error=%v, want interrupted stream", response, err)
				}
				return
			}
			if test.errorContains != "" {
				if err == nil || !strings.Contains(err.Error(), test.errorContains) || response != nil {
					t.Fatalf("response=%+v error=%v, want %q", response, err, test.errorContains)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if response.Content != "answer" || chunks.String() != "answer" {
				t.Fatalf("response=%+v chunks=%q", response, chunks.String())
			}
			if response.Usage.TotalTokens != test.wantUsage {
				t.Fatalf("usage=%+v, want total %d", response.Usage, test.wantUsage)
			}
		})
	}
}

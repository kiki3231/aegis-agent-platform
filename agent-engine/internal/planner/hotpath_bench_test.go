package planner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/agent-platform/agent-engine/internal/llm"
)

func BenchmarkReactFinalAnswer(b *testing.B) {
	client := &scriptedLLM{steps: []llm.Response{{Content: "答案是 42"}}}
	loop, _ := newTestLoop(client)
	emitted := 0
	emitter := EmitterFunc(func(context.Context, Event) error {
		emitted++
		return nil
	})
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		result, err := loop.Run(context.Background(), Options{SessionID: "bench", Model: "mock"}, nil, nil, "6*7", emitter)
		if err != nil || result.Answer != "答案是 42" {
			b.Fatalf("result=%+v err=%v", result, err)
		}
	}
	b.StopTimer()
	if emitted != b.N {
		b.Fatalf("emitted %d token events, want %d", emitted, b.N)
	}
}

// 旧实现副本：仅用于同进程对照，不作为生产路径。

func clipOld(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "..."
}

func estimateTokensOld(msgs []llm.Message) int {
	total := 0
	for _, m := range msgs {
		total += len([]rune(m.Content))/2 + 8
		for _, tc := range m.ToolCalls {
			total += (len(tc.Function.Name) + len(tc.Function.Arguments)) / 3
		}
	}
	return total
}

func joinLinesOld(lines []string) string {
	out := ""
	for i, l := range lines {
		if i > 0 {
			out += "\n"
		}
		out += l
	}
	return out
}

func callsSignatureOld(calls []llm.ToolCall) string {
	h := sha256.New()
	for _, c := range calls {
		h.Write([]byte(c.Function.Name))
		h.Write([]byte(c.Function.Arguments))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func benchMessages() []llm.Message {
	long := strings.Repeat("工具返回的很长中文内容abcdef", 80)
	msgs := make([]llm.Message, 0, 24)
	msgs = append(msgs, llm.Message{Role: "system", Content: "你是助手"})
	for i := 0; i < 10; i++ {
		msgs = append(msgs,
			llm.Message{Role: "user", Content: long[:200]},
			llm.Message{Role: "assistant", Content: long, ToolCalls: []llm.ToolCall{{
				Function: llm.FunctionCall{Name: "http_request", Arguments: `{"url":"https://example.com/path"}`},
			}}},
			llm.Message{Role: "tool", Content: long},
		)
	}
	return msgs
}

func TestClipMatchesOld(t *testing.T) {
	samples := []string{"", "abc", "你好世界", strings.Repeat("中", 50) + "abc", "🙂x"}
	for _, s := range samples {
		if clip(s, 8) != clipOld(s, 8) {
			t.Fatalf("clip mismatch %q: new=%q old=%q", s, clip(s, 8), clipOld(s, 8))
		}
	}
}

func TestEstimateTokensMatchesOld(t *testing.T) {
	msgs := benchMessages()
	if EstimateTokens(msgs) != estimateTokensOld(msgs) {
		t.Fatalf("estimate mismatch new=%d old=%d", EstimateTokens(msgs), estimateTokensOld(msgs))
	}
}

func TestJoinLinesMatchesOld(t *testing.T) {
	lines := []string{"a", "你好", "c"}
	if strings.Join(lines, "\n") != joinLinesOld(lines) {
		t.Fatal("join mismatch")
	}
}

func BenchmarkClipOld(b *testing.B) {
	s := strings.Repeat("你好世界hello", 200)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = clipOld(s, 80)
	}
}

func BenchmarkClipNew(b *testing.B) {
	s := strings.Repeat("你好世界hello", 200)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = clip(s, 80)
	}
}

func BenchmarkEstimateTokensOld(b *testing.B) {
	msgs := benchMessages()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = estimateTokensOld(msgs)
	}
}

func BenchmarkEstimateTokensNew(b *testing.B) {
	msgs := benchMessages()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = EstimateTokens(msgs)
	}
}

func BenchmarkJoinLinesOld(b *testing.B) {
	lines := make([]string, 40)
	for i := range lines {
		lines[i] = strings.Repeat("摘要行内容", 8)
	}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = joinLinesOld(lines)
	}
}

func BenchmarkJoinLinesNew(b *testing.B) {
	lines := make([]string, 40)
	for i := range lines {
		lines[i] = strings.Repeat("摘要行内容", 8)
	}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = strings.Join(lines, "\n")
	}
}

func BenchmarkTokenMarshalMap(b *testing.B) {
	delta := "一段增量token"
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_, _ = json.Marshal(map[string]string{"content": delta})
	}
}

func BenchmarkTokenMarshalStruct(b *testing.B) {
	delta := "一段增量token"
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_, _ = json.Marshal(tokenPayload{Content: delta})
	}
}

func BenchmarkEmitTokenNew(b *testing.B) {
	em := EmitterFunc(func(context.Context, Event) error { return nil })
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = EmitToken(context.Background(), em, "s1", "", "一段增量token")
	}
}

func BenchmarkEmitJSONMap(b *testing.B) {
	em := EmitterFunc(func(context.Context, Event) error { return nil })
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = EmitJSON(context.Background(), em, "s1", EventToken, "", map[string]string{"content": "一段增量token"})
	}
}

func BenchmarkCallsSignatureOld(b *testing.B) {
	calls := []llm.ToolCall{{Function: llm.FunctionCall{Name: "http_request", Arguments: `{"url":"https://example.com"}`}}}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = callsSignatureOld(calls)
	}
}

func BenchmarkCallsSignatureNew(b *testing.B) {
	calls := []llm.ToolCall{{Function: llm.FunctionCall{Name: "http_request", Arguments: `{"url":"https://example.com"}`}}}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = callsSignature(calls)
	}
}

func BenchmarkRuneCountVsSlice(b *testing.B) {
	s := strings.Repeat("你好世界hello", 200)
	b.Run("runeSlice", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			_ = len([]rune(s))
		}
	})
	b.Run("utf8Count", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			_ = utf8.RuneCountInString(s)
		}
	})
}

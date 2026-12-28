package planner

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/agent-platform/agent-engine/internal/llm"
)

func TestCompactUnderBudgetNoChange(t *testing.T) {
	cm := NewContextManager(24000, 0.7, nil)
	msgs := []llm.Message{
		{Role: "system", Content: "你是助手"},
		{Role: "user", Content: "你好"},
	}
	out := cm.Compact(context.Background(), "s1", msgs)
	if len(out) != 2 {
		t.Fatalf("预算内不应压缩，得到 %d 条", len(out))
	}
}

func TestCompactOverBudget(t *testing.T) {
	store := NewMemoryResultStore()
	cm := NewContextManager(100, 0.7, store) // 极小预算强制触发

	long := strings.Repeat("工具返回的很长内容", 100)
	msgs := []llm.Message{
		{Role: "system", Content: "你是助手"},
		{Role: "user", Content: "查一下"},
		{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "c1", Function: llm.FunctionCall{Name: "http_request", Arguments: `{"url":"http://a"}`}}}},
		{Role: "tool", Content: long, ToolCallID: "c1"},
		// 最近 6 条保护区
		{Role: "user", Content: "m1"}, {Role: "assistant", Content: "r1"},
		{Role: "user", Content: "m2"}, {Role: "assistant", Content: "r2"},
		{Role: "user", Content: "m3"}, {Role: "assistant", Content: "r3"},
	}
	out := cm.Compact(context.Background(), "s1", msgs)

	if out[0].Role != "system" {
		t.Fatal("system prompt 必须保留在首位")
	}
	// 压缩后：system + 摘要 + 最近6条
	if len(out) != 8 {
		t.Fatalf("期望 8 条，得到 %d", len(out))
	}
	if !strings.Contains(out[1].Content, "toolresult:s1:") {
		t.Errorf("摘要应包含外置引用 key: %s", clip(out[1].Content, 200))
	}
	// 完整结果应已外置
	if v, err := store.Load(context.Background(), "toolresult:s1:3"); err != nil || v != long {
		t.Errorf("完整工具结果应存入 store")
	}
	// 最近消息不动
	if out[len(out)-1].Content != "r3" {
		t.Errorf("保护区消息不应被压缩")
	}
}

func TestCompactPreservesCompleteToolExchange(t *testing.T) {
	for _, recentMessages := range []int{4, 5} {
		t.Run(strconv.Itoa(recentMessages), func(t *testing.T) {
			msgs := []llm.Message{
				{Role: "system", Content: "system"},
				{Role: "user", Content: strings.Repeat("long input", 50)},
				{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "a"}, {ID: "b"}}},
				{Role: "tool", ToolCallID: "a", Content: "one"},
				{Role: "tool", ToolCallID: "b", Content: "two"},
			}
			for i := 0; i < recentMessages; i++ {
				msgs = append(msgs, llm.Message{Role: "user", Content: "continue"})
			}
			out := NewContextManager(1, 1, nil).Compact(context.Background(), "s", msgs)
			pending := make(map[string]bool)
			for i, msg := range out {
				if msg.Role == "assistant" {
					for _, call := range msg.ToolCalls {
						pending[call.ID] = true
					}
				}
				if msg.Role == "tool" {
					if !pending[msg.ToolCallID] {
						t.Fatalf("orphan tool result at output[%d], call_id=%s", i, msg.ToolCallID)
					}
					delete(pending, msg.ToolCallID)
				}
			}
			if len(pending) != 0 {
				t.Fatalf("tool calls lost their results: %v", pending)
			}
		})
	}
}

func TestClipUTF8AndShortCircuit(t *testing.T) {
	if got := clip("你好世界", 2); got != "你好..." {
		t.Fatalf("中文截断: %q", got)
	}
	s := "hello"
	if clip(s, 10) != s {
		t.Fatal("未超长应返回原串")
	}
	if clip("🙂🙂🙂", 2) != "🙂🙂..." {
		t.Fatalf("emoji 截断: %q", clip("🙂🙂🙂", 2))
	}
}

func TestEstimateTokensNoAllocSemantics(t *testing.T) {
	msgs := []llm.Message{
		{Role: "user", Content: "你好世界hello"},
		{Role: "assistant", ToolCalls: []llm.ToolCall{{Function: llm.FunctionCall{Name: "calculator", Arguments: `{"e":"1+1"}`}}}},
	}
	if EstimateTokens(msgs) <= 0 {
		t.Fatal("估算应为正")
	}
}

package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// MockClient 无 API Key 时的降级实现，用于本地联调与单测：
//   - 用户消息包含"算/计算/calc"且上下文还没有工具结果 -> 发起 calculator 调用
//   - 上下文里已有 tool 结果 -> 基于结果给出最终回答（流式逐字吐出）
//   - 其余 -> 直接流式回复固定文案
//
// TODO(用户手动填写): 配置 LLM_API_KEY 后自动切换为真实模型，见 internal/config/config.go。
type MockClient struct{}

func NewMockClient() Client { return &MockClient{} }

func (m *MockClient) Chat(ctx context.Context, req Request, onChunk func(StreamChunk)) (*Response, error) {
	lastUser, lastToolResult := "", ""
	for _, msg := range req.Messages {
		switch msg.Role {
		case "user":
			lastUser = msg.Content
		case "tool":
			lastToolResult = msg.Content
		}
	}

	// 已有工具结果：给最终回答
	if lastToolResult != "" {
		return m.streamText(ctx, fmt.Sprintf("[Mock LLM] 根据工具返回的结果：%s", truncate(lastToolResult, 200)), onChunk)
	}

	// 需要计算且有 calculator 工具：发起 tool_call
	if hasTool(req.Tools, "calculator") && containsAny(lastUser, "算", "计算", "calc", "+", "*") {
		expr := extractExpr(lastUser)
		args, _ := json.Marshal(map[string]string{"expression": expr})
		return &Response{
			ToolCalls: []ToolCall{{
				ID:       fmt.Sprintf("mock-call-%d", time.Now().UnixNano()),
				Type:     "function",
				Function: FunctionCall{Name: "calculator", Arguments: string(args)},
			}},
			Usage: Usage{PromptTokens: 50, CompletionTokens: 20, TotalTokens: 70},
		}, nil
	}

	return m.streamText(ctx, "[Mock LLM] 你好，我是未接入真实模型的演示回复。配置 LLM_API_KEY 后即可使用真实 LLM。你说的是："+truncate(lastUser, 100), onChunk)
}

func (m *MockClient) streamText(ctx context.Context, text string, onChunk func(StreamChunk)) (*Response, error) {
	if onChunk != nil {
		for _, r := range text {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			default:
			}
			onChunk(StreamChunk{ContentDelta: string(r)})
			time.Sleep(10 * time.Millisecond) // 模拟流式节奏
		}
	}
	return &Response{Content: text, Usage: Usage{PromptTokens: 50, CompletionTokens: len([]rune(text)), TotalTokens: 50 + len([]rune(text))}}, nil
}

func hasTool(tools []ToolSchema, name string) bool {
	for _, t := range tools {
		if t.Function.Name == name {
			return true
		}
	}
	return false
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// extractExpr 从用户输入中粗略提取算式（仅 Mock 用途）
func extractExpr(s string) string {
	var sb strings.Builder
	for _, r := range s {
		if (r >= '0' && r <= '9') || strings.ContainsRune("+-*/%^(). ", r) {
			sb.WriteRune(r)
		}
	}
	expr := strings.TrimSpace(sb.String())
	if expr == "" {
		expr = "1+1"
	}
	return expr
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "..."
}

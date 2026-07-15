package llm

import "context"

// Message 对话消息（OpenAI 兼容结构）
type Message struct {
	Role       string     `json:"role"` // system / user / assistant / tool
	Content    string     `json:"content"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

// ToolCall LLM 发起的工具调用
type ToolCall struct {
	ID       string       `json:"id"`
	Type     string       `json:"type"` // 固定 "function"
	Function FunctionCall `json:"function"`
}

type FunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"` // JSON 字符串
}

// ToolSchema function calling 的工具描述
type ToolSchema struct {
	Type     string         `json:"type"` // 固定 "function"
	Function FunctionSchema `json:"function"`
}

type FunctionSchema struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"` // JSON Schema
}

// Request 一次 LLM 调用请求
type Request struct {
	Model       string
	Messages    []Message
	Tools       []ToolSchema
	Temperature float64
	Stream      bool
}

// Usage token 用量
type Usage struct {
	PromptTokens     int `json:"prompt"`
	CompletionTokens int `json:"completion"`
	TotalTokens      int `json:"total"`
}

// Response 非流式/流式聚合后的完整响应
type Response struct {
	Content   string
	ToolCalls []ToolCall
	Usage     Usage
}

// StreamChunk 流式回调的增量片段
type StreamChunk struct {
	ContentDelta string // 增量文本（final answer 逐 token 吐出）
}

// Client LLM 调用抽象。实现：openaiClient（生产）/ MockClient（无 Key 联调）。
type Client interface {
	// Chat 调用模型。onChunk 非 nil 时对纯文本回答启用流式，每个增量片段回调一次；
	// 返回值始终是聚合后的完整响应（含 tool_calls 与 usage）。
	Chat(ctx context.Context, req Request, onChunk func(StreamChunk)) (*Response, error)
}

package tool

import (
	"context"
	"encoding/json"
)

// Definition 工具定义（与 tools 表 / etcd 注册内容对齐）
type Definition struct {
	ID                   int64           `json:"id"`
	Name                 string          `json:"name"`
	Description          string          `json:"description"`
	Type                 string          `json:"type"` // builtin / http / mcp
	Schema               json.RawMessage `json:"schema"`
	Endpoint             string          `json:"endpoint,omitempty"`
	TimeoutMs            int             `json:"timeout_ms"`
	RequiresConfirmation bool            `json:"requires_confirmation"`
	ReadOnly             bool            `json:"read_only"`
	IdempotencyKey       string          `json:"idempotency_key,omitempty"`
	// MCP 工具专用：来源 server 名（工具名已带 mcp__{server}__ 前缀）
	McpServer string `json:"mcp_server,omitempty"`
}

// Handler 工具执行函数。arguments 为 LLM 生成的 JSON 参数。
type Handler func(ctx context.Context, arguments json.RawMessage) (string, error)

// Tool 定义 + 执行体
type Tool struct {
	Def     Definition
	Handler Handler
}

// SchemaAsMap 将 JSON Schema 转为 map（组装 function calling 声明用）
func (t *Tool) SchemaAsMap() map[string]any {
	var m map[string]any
	if len(t.Def.Schema) > 0 {
		_ = json.Unmarshal(t.Def.Schema, &m)
	}
	if m == nil {
		m = map[string]any{"type": "object", "properties": map[string]any{}}
	}
	return m
}

package planner

import (
	"context"
	"encoding/json"
	"time"
)

type tokenPayload struct {
	Content string `json:"content"`
}

// EventType 与 proto AgentEvent.EventType 对齐
type EventType string

const (
	EventThought        EventType = "thought"
	EventToolCall       EventType = "tool_call"
	EventToolResult     EventType = "tool_result"
	EventConfirmRequest EventType = "confirm_request"
	EventToken          EventType = "token"
	EventDone           EventType = "done"
	EventError          EventType = "error"
)

// Event 引擎内部事件，gRPC 层转换为 proto AgentEvent
type Event struct {
	SessionID   string
	Type        EventType
	Data        json.RawMessage
	TimestampMs int64
	AgentName   string // supervisor 模式下事件来源 worker 名，空 = 主体
}

// Emitter 事件发射接口，ReAct 循环通过它输出过程事件
type Emitter interface {
	Emit(ctx context.Context, e Event) error
}

// EmitterFunc 函数适配器
type EmitterFunc func(ctx context.Context, e Event) error

func (f EmitterFunc) Emit(ctx context.Context, e Event) error { return f(ctx, e) }

// EmitJSON 便捷方法：payload 序列化后发射
func EmitJSON(ctx context.Context, em Emitter, sessionID string, t EventType, agentName string, payload any) error {
	data, _ := json.Marshal(payload)
	return emitRaw(ctx, em, sessionID, t, agentName, data)
}

// EmitToken 流式 TOKEN 热路径：定型结构体，避免 map 反射。
func EmitToken(ctx context.Context, em Emitter, sessionID, agentName, delta string) error {
	data, _ := json.Marshal(tokenPayload{Content: delta})
	return emitRaw(ctx, em, sessionID, EventToken, agentName, data)
}

func emitRaw(ctx context.Context, em Emitter, sessionID string, t EventType, agentName string, data []byte) error {
	return em.Emit(ctx, Event{
		SessionID:   sessionID,
		Type:        t,
		Data:        data,
		TimestampMs: time.Now().UnixMilli(),
		AgentName:   agentName,
	})
}

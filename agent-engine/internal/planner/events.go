package planner

import (
	"context"
	"encoding/json"
	"sync"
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

// ---- 危险工具人工确认中枢 ----

// ConfirmHub 管理 confirm_request 的等待/应答。
// ReAct 循环在需要确认时注册等待通道，gRPC ConfirmToolCall 送达用户决定。
type ConfirmHub struct {
	mu      sync.Mutex
	pending map[string]chan ConfirmDecision // key: sessionID + "/" + callID
}

type ConfirmDecision struct {
	Approved bool
	Reason   string
}

func NewConfirmHub() *ConfirmHub {
	return &ConfirmHub{pending: make(map[string]chan ConfirmDecision)}
}

// Wait 阻塞等待用户确认（带超时）。超时视为拒绝。
func (h *ConfirmHub) Wait(ctx context.Context, sessionID, callID string, timeout time.Duration) ConfirmDecision {
	key := sessionID + "/" + callID
	ch := make(chan ConfirmDecision, 1)

	h.mu.Lock()
	h.pending[key] = ch
	h.mu.Unlock()

	defer func() {
		h.mu.Lock()
		delete(h.pending, key)
		h.mu.Unlock()
	}()

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case d := <-ch:
		return d
	case <-timer.C:
		return ConfirmDecision{Approved: false, Reason: "确认等待超时，已自动拒绝"}
	case <-ctx.Done():
		return ConfirmDecision{Approved: false, Reason: "会话已取消"}
	}
}

// Resolve 用户应答送达。返回 false 表示没有等待中的确认（可能已超时）。
func (h *ConfirmHub) Resolve(sessionID, callID string, d ConfirmDecision) bool {
	h.mu.Lock()
	ch, ok := h.pending[sessionID+"/"+callID]
	h.mu.Unlock()
	if !ok {
		return false
	}
	select {
	case ch <- d:
		return true
	default:
		return false
	}
}

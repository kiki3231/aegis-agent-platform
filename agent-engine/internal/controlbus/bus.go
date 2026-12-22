// Package controlbus 提供跨 Engine 实例的轻量控制总线（Redis Pub/Sub）。
// 解决多实例 + Envoy ROUND_ROBIN 下 CancelSession / ConfirmToolCall 命中错误实例的问题。
package controlbus

import (
	"context"
	"encoding/json"
	"log/slog"

	"github.com/redis/go-redis/v9"
)

const (
	ChannelCancel  = "aegis:ctrl:cancel"
	ChannelConfirm = "aegis:ctrl:confirm"
)

type CancelMsg struct {
	SessionID string `json:"session_id"`
}

type ConfirmMsg struct {
	SessionID string `json:"session_id"`
	CallID    string `json:"call_id"`
	Approved  bool   `json:"approved"`
	Reason    string `json:"reason,omitempty"`
}

// Bus 发布与订阅跨实例控制指令。
type Bus interface {
	PublishCancel(ctx context.Context, sessionID string) error
	PublishConfirm(ctx context.Context, msg ConfirmMsg) error
}

// RedisBus 基于共享 Redis 连接池的 Pub/Sub 控制总线。
type RedisBus struct {
	client *redis.Client
}

func NewRedisBus(client *redis.Client) *RedisBus {
	return &RedisBus{client: client}
}

func (b *RedisBus) PublishCancel(ctx context.Context, sessionID string) error {
	payload, err := json.Marshal(CancelMsg{SessionID: sessionID})
	if err != nil {
		return err
	}
	return b.client.Publish(ctx, ChannelCancel, payload).Err()
}

func (b *RedisBus) PublishConfirm(ctx context.Context, msg ConfirmMsg) error {
	payload, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	return b.client.Publish(ctx, ChannelConfirm, payload).Err()
}

// Subscribe 启动监听循环直到 ctx 取消，将跨实例取消/确认事件投递给本地 handler。
func (b *RedisBus) Subscribe(ctx context.Context, onCancel func(sessionID string), onConfirm func(msg ConfirmMsg)) {
	ps := b.client.Subscribe(ctx, ChannelCancel, ChannelConfirm)
	defer func() { _ = ps.Close() }()

	ch := ps.Channel()
	for {
		select {
		case <-ctx.Done():
			return
		case m, ok := <-ch:
			if !ok {
				return
			}
			switch m.Channel {
			case ChannelCancel:
				var msg CancelMsg
				if err := json.Unmarshal([]byte(m.Payload), &msg); err != nil {
					slog.Warn("controlbus_bad_cancel_msg", "err", err)
					continue
				}
				if msg.SessionID != "" && onCancel != nil {
					onCancel(msg.SessionID)
				}
			case ChannelConfirm:
				var msg ConfirmMsg
				if err := json.Unmarshal([]byte(m.Payload), &msg); err != nil {
					slog.Warn("controlbus_bad_confirm_msg", "err", err)
					continue
				}
				if msg.SessionID != "" && msg.CallID != "" && onConfirm != nil {
					onConfirm(msg)
				}
			}
		}
	}
}

package consumer

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/segmentio/kafka-go"

	"github.com/agent-platform/agent-ingest/internal/ingest"
)

// Handler 处理单条 Kafka 消息 value。
type Handler interface {
	Handle(ctx context.Context, raw []byte) error
}

// Config Kafka 消费配置。
type Config struct {
	Brokers []string
	Topic   string
	GroupID string
	MaxWait time.Duration
}

// Runner 使用 kafka-go Reader 消费 doc.ingest（at-least-once：先处理再 CommitMessages）。
type Runner struct {
	Reader  MessageReader
	Handler Handler
	Log     *slog.Logger
}

// MessageReader 保留消费循环所需的读取、提交与关闭操作。
type MessageReader interface {
	FetchMessage(context.Context) (kafka.Message, error)
	CommitMessages(context.Context, ...kafka.Message) error
	Close() error
}

func NewRunner(cfg Config, handler Handler, log *slog.Logger) *Runner {
	if log == nil {
		log = slog.Default()
	}
	r := kafka.NewReader(kafka.ReaderConfig{
		Brokers:        cfg.Brokers,
		Topic:          cfg.Topic,
		GroupID:        cfg.GroupID,
		MinBytes:       1,
		MaxBytes:       10e6,
		MaxWait:        cfg.MaxWait,
		CommitInterval: 0, // 手动提交，保证处理成功后再提交
		StartOffset:    kafka.FirstOffset,
	})
	return &Runner{Reader: r, Handler: handler, Log: log}
}

func (r *Runner) Close() error {
	return r.Reader.Close()
}

// Run 阻塞直到 ctx 取消。
func (r *Runner) Run(ctx context.Context) error {
	for {
		msg, err := r.Reader.FetchMessage(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
		if err := r.Handler.Handle(ctx, msg.Value); err != nil {
			var perm *ingest.PermanentError
			if errors.As(err, &perm) {
				r.Log.Error("ingest_permanent_error_commit",
					"topic", msg.Topic, "partition", msg.Partition, "offset", msg.Offset, "err", err)
				if cerr := r.Reader.CommitMessages(ctx, msg); cerr != nil {
					r.Log.Error("ingest_commit_failed", "offset", msg.Offset, "err", cerr)
					return cerr
				}
				continue
			}
			r.Log.Error("ingest_handle_failed",
				"topic", msg.Topic, "partition", msg.Partition, "offset", msg.Offset, "err", err)
			// 瞬时失败不提交 → at-least-once 重投；Inbox 防重复 chunk
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Second):
			}
			continue
		}
		if err := r.Reader.CommitMessages(ctx, msg); err != nil {
			r.Log.Error("ingest_commit_failed", "offset", msg.Offset, "err", err)
			return err
		}
	}
}

// SplitBrokers 解析逗号分隔 broker 列表。
func SplitBrokers(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

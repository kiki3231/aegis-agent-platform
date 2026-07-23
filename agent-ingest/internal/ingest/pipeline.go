package ingest

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/agent-platform/agent-ingest/internal/chunk"
	"github.com/agent-platform/agent-ingest/internal/embed"
	"github.com/agent-platform/agent-ingest/internal/message"
)

// PermanentError 表示不可通过重试修复的消息（毒丸）：应提交 offset，避免死循环。
type PermanentError struct {
	Err error
}

func (e *PermanentError) Error() string { return e.Err.Error() }
func (e *PermanentError) Unwrap() error { return e.Err }

// Processor 切片持久化 + 向量回写。
type Processor interface {
	ProcessMarkdown(ctx context.Context, topic string, raw []byte, msg *message.DocIngest, chunks []chunk.Chunk, maxRunes int) (skipped bool, docID int64, err error)
	ChunksNeedingEmbed(ctx context.Context, docID int64) ([]chunk.Chunk, error)
	WriteEmbeddings(ctx context.Context, docID int64, vectors map[int][]float32) error
	MarkDocumentDone(ctx context.Context, docID int64) error
	MarkDocChunkedPublished(ctx context.Context, docID int64) error
}

// Pipeline 解析 → 切片 → Inbox/Store → Embedding → pgvector。
type Pipeline struct {
	Store    Processor
	Embedder embed.Client
	Topic    string
	MaxRunes int
	Log      *slog.Logger
}

func (p *Pipeline) Handle(ctx context.Context, raw []byte) error {
	log := p.Log
	if log == nil {
		log = slog.Default()
	}
	msg, err := message.ParseDocIngest(raw)
	if err != nil {
		return &PermanentError{Err: fmt.Errorf("parse: %w", err)}
	}
	chunks := chunk.SplitMarkdown(msg.Content, chunk.Options{MaxRunes: p.MaxRunes})
	if len(chunks) == 0 {
		return &PermanentError{Err: fmt.Errorf("no chunks produced for message_id=%s", msg.MessageID)}
	}
	skipped, docID, err := p.Store.ProcessMarkdown(ctx, p.Topic, raw, msg, chunks, p.MaxRunes)
	if err != nil {
		return err
	}
	if skipped {
		log.Info("ingest_skipped_duplicate", "message_id", msg.MessageID, "doc_id", docID)
	} else {
		log.Info("ingest_chunked", "message_id", msg.MessageID, "doc_id", docID, "chunks", len(chunks))
	}

	if err := p.ensureEmbeddings(ctx, docID, chunks); err != nil {
		return err
	}
	log.Info("ingest_embedded", "message_id", msg.MessageID, "doc_id", docID)
	return nil
}

func (p *Pipeline) ensureEmbeddings(ctx context.Context, docID int64, fallback []chunk.Chunk) error {
	if p.Embedder == nil {
		return fmt.Errorf("embedder not configured")
	}
	need, err := p.Store.ChunksNeedingEmbed(ctx, docID)
	if err != nil {
		return err
	}
	if len(need) == 0 {
		// 可能全部已有向量（重放）；仍确保状态与 Outbox 收口
		if err := p.Store.MarkDocumentDone(ctx, docID); err != nil {
			return err
		}
		return p.Store.MarkDocChunkedPublished(ctx, docID)
	}
	// 新入库路径：ChunksNeedingEmbed 应覆盖全部；若 store 为 memory 且刚写入，用 need
	_ = fallback

	texts := make([]string, len(need))
	for i, c := range need {
		texts[i] = c.Content
	}
	vecs, err := p.Embedder.Embed(ctx, texts)
	if err != nil {
		return fmt.Errorf("embed: %w", err)
	}
	if len(vecs) != len(need) {
		return fmt.Errorf("embed result size %d != %d", len(vecs), len(need))
	}
	m := make(map[int][]float32, len(need))
	for i, c := range need {
		if len(vecs[i]) != p.Embedder.Dims() {
			return &PermanentError{Err: fmt.Errorf("embed dims=%d want %d", len(vecs[i]), p.Embedder.Dims())}
		}
		m[c.Index] = vecs[i]
	}
	if err := p.Store.WriteEmbeddings(ctx, docID, m); err != nil {
		return err
	}
	if err := p.Store.MarkDocumentDone(ctx, docID); err != nil {
		return err
	}
	return p.Store.MarkDocChunkedPublished(ctx, docID)
}

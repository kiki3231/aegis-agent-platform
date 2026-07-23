package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/agent-platform/agent-ingest/internal/chunk"
	"github.com/agent-platform/agent-ingest/internal/message"
)

const (
	AggregateKBDocument = "kb_document"
	EventDocChunked     = "DOC_CHUNKED"
	OutboxPending       = "PENDING"

	InboxProcessing = "PROCESSING"
	InboxDone       = "DONE"
	InboxFailed     = "FAILED"
)

// ClaimResult 描述 Inbox 抢占结果。
type ClaimResult struct {
	Claimed bool
	Status  string
	DocID   int64
}

// Store PostgreSQL 入库（Inbox + chunks + Outbox，同一事务）。
type Store struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

func (s *Store) Pool() *pgxpool.Pool { return s.pool }

func (s *Store) Close() { s.pool.Close() }

// ProcessMarkdown 在单事务内：Inbox 抢占 → 写文档/切片 → Outbox DOC_CHUNKED → 标记 DONE。
// 已 DONE 的 message_id 直接跳过（at-least-once 重放安全）。
func (s *Store) ProcessMarkdown(ctx context.Context, topic string, raw []byte, msg *message.DocIngest, chunks []chunk.Chunk, maxRunes int) (skipped bool, docID int64, err error) {
	digest := message.Digest(raw)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, 0, err
	}
	defer tx.Rollback(ctx)

	claim, err := claimInbox(ctx, tx, msg.MessageID, topic, digest)
	if err != nil {
		return false, 0, err
	}
	if !claim.Claimed {
		if claim.Status == InboxDone {
			return true, claim.DocID, nil
		}
		// PROCESSING 被其他实例占用：返回错误以便 Kafka 稍后重试（at-least-once）
		return false, 0, fmt.Errorf("inbox message %s status=%s", msg.MessageID, claim.Status)
	}

	docID, err = upsertDocument(ctx, tx, msg)
	if err != nil {
		_ = markInboxFailed(ctx, tx, msg.MessageID, err.Error())
		_ = tx.Commit(ctx)
		return false, 0, err
	}

	if err := replaceChunks(ctx, tx, docID, chunks); err != nil {
		_ = markInboxFailed(ctx, tx, msg.MessageID, err.Error())
		_ = tx.Commit(ctx)
		return false, docID, err
	}

	if err := enqueueDocChunked(ctx, tx, docID, msg, len(chunks), maxRunes); err != nil {
		_ = markInboxFailed(ctx, tx, msg.MessageID, err.Error())
		_ = tx.Commit(ctx)
		return false, docID, err
	}

	if _, err := tx.Exec(ctx, `
		UPDATE ingest_inbox
		SET status = $2, doc_id = $3, chunk_count = $4, error_message = '', processed_at = now()
		WHERE message_id = $1`,
		msg.MessageID, InboxDone, docID, len(chunks)); err != nil {
		return false, docID, err
	}

	// 切片已落库；向量化在事务外完成后再标 done（见 Pipeline + WriteEmbeddings）
	if _, err := tx.Exec(ctx, `
		UPDATE kb_documents SET status = 'chunked' WHERE id = $1`, docID); err != nil {
		return false, docID, err
	}

	if err := tx.Commit(ctx); err != nil {
		return false, docID, err
	}
	return false, docID, nil
}

func claimInbox(ctx context.Context, tx pgx.Tx, messageID, topic, digest string) (ClaimResult, error) {
	var status string
	var docID *int64
	err := tx.QueryRow(ctx, `
		INSERT INTO ingest_inbox (message_id, topic, status, payload_digest)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (message_id) DO UPDATE
		SET status = EXCLUDED.status,
		    topic = EXCLUDED.topic,
		    payload_digest = EXCLUDED.payload_digest,
		    error_message = '',
		    processed_at = NULL,
		    received_at = now()
		WHERE ingest_inbox.status = $5
		RETURNING status, doc_id`,
		messageID, topic, InboxProcessing, digest, InboxFailed,
	).Scan(&status, &docID)
	if err == pgx.ErrNoRows {
		err = tx.QueryRow(ctx, `SELECT status, doc_id FROM ingest_inbox WHERE message_id = $1`, messageID).
			Scan(&status, &docID)
		if err != nil {
			return ClaimResult{}, err
		}
		var id int64
		if docID != nil {
			id = *docID
		}
		return ClaimResult{Claimed: false, Status: status, DocID: id}, nil
	}
	if err != nil {
		return ClaimResult{}, err
	}
	return ClaimResult{Claimed: true, Status: status}, nil
}

func markInboxFailed(ctx context.Context, tx pgx.Tx, messageID, errMsg string) error {
	if len(errMsg) > 2000 {
		errMsg = errMsg[:2000]
	}
	_, err := tx.Exec(ctx, `
		UPDATE ingest_inbox
		SET status = $2, error_message = $3, processed_at = now()
		WHERE message_id = $1`, messageID, InboxFailed, errMsg)
	return err
}

func upsertDocument(ctx context.Context, tx pgx.Tx, msg *message.DocIngest) (int64, error) {
	var docID int64
	err := tx.QueryRow(ctx, `
		SELECT id FROM kb_documents WHERE kb_id = $1 AND external_id = $2`,
		msg.KBID, msg.ExternalID).Scan(&docID)
	if err == nil {
		_, err = tx.Exec(ctx, `
			UPDATE kb_documents
			SET title = $2, source = $3, status = 'processing'
			WHERE id = $1`, docID, msg.Title, msg.Source)
		return docID, err
	}
	if err != pgx.ErrNoRows {
		return 0, err
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO kb_documents (kb_id, title, source, status, external_id)
		VALUES ($1, $2, $3, 'processing', $4)
		RETURNING id`,
		msg.KBID, msg.Title, msg.Source, msg.ExternalID,
	).Scan(&docID)
	return docID, err
}

func replaceChunks(ctx context.Context, tx pgx.Tx, docID int64, chunks []chunk.Chunk) error {
	if _, err := tx.Exec(ctx, `DELETE FROM kb_chunks WHERE doc_id = $1`, docID); err != nil {
		return err
	}
	for _, c := range chunks {
		if _, err := tx.Exec(ctx, `
			INSERT INTO kb_chunks (doc_id, chunk_index, content)
			VALUES ($1, $2, $3)`, docID, c.Index, c.Content); err != nil {
			return err
		}
	}
	return nil
}

func enqueueDocChunked(ctx context.Context, tx pgx.Tx, docID int64, msg *message.DocIngest, chunkCount, maxRunes int) error {
	payload, err := json.Marshal(map[string]any{
		"doc_id":       docID,
		"kb_id":        msg.KBID,
		"external_id":  msg.ExternalID,
		"message_id":   msg.MessageID,
		"chunk_count":  chunkCount,
		"content_type": msg.ContentType,
		"max_runes":    maxRunes,
		"embedding":    "pending",
	})
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO outbox_events (aggregate_type, aggregate_id, event_type, payload, status)
		VALUES ($1, $2, $3, $4::jsonb, $5)`,
		AggregateKBDocument, strconv.FormatInt(docID, 10), EventDocChunked, string(payload), OutboxPending)
	return err
}

-- 阶段 6 第一批：RAG 入库 Inbox、文档外部幂等键、chunk 唯一约束
-- 用法：psql "$POSTGRES_DSN" -f data/migrations/004_rag_ingest_inbox.sql
-- 语义：Kafka at-least-once；Inbox 去重；不承诺 exactly-once

ALTER TABLE kb_documents
    ADD COLUMN IF NOT EXISTS external_id VARCHAR(256) NOT NULL DEFAULT '';

CREATE UNIQUE INDEX IF NOT EXISTS idx_kb_documents_kb_external
    ON kb_documents(kb_id, external_id)
    WHERE external_id IS NOT NULL AND external_id <> '';

-- 重复入库不得产生重复 chunk
DROP INDEX IF EXISTS idx_kb_chunks_doc;
CREATE UNIQUE INDEX IF NOT EXISTS idx_kb_chunks_doc ON kb_chunks(doc_id, chunk_index);

CREATE TABLE IF NOT EXISTS ingest_inbox (
    message_id     VARCHAR(128) PRIMARY KEY,
    topic          VARCHAR(128) NOT NULL DEFAULT 'doc.ingest',
    status         VARCHAR(16) NOT NULL DEFAULT 'PROCESSING', -- PROCESSING / DONE / FAILED
    doc_id         BIGINT,
    chunk_count    INT NOT NULL DEFAULT 0,
    error_message  TEXT NOT NULL DEFAULT '',
    payload_digest VARCHAR(64) NOT NULL DEFAULT '',
    received_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    processed_at   TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_ingest_inbox_status ON ingest_inbox(status, received_at);

COMMENT ON TABLE ingest_inbox IS 'Kafka doc.ingest 消费 Inbox：message_id 幂等，防重复生成 chunk';
COMMENT ON COLUMN kb_documents.external_id IS '业务侧文档幂等键（如 source URI / 上传 ID）；空串表示未设';

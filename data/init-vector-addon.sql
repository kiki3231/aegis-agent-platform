-- 在已执行 init-core.sql 的数据库上，补装 pgvector 向量能力（阶段 6 RAG 前执行）
-- 前提：CREATE EXTENSION vector 已成功（见 tips/pgvector-setup.md）

CREATE EXTENSION IF NOT EXISTS vector;

-- 若 kb_chunks 已有数据且无 embedding 列，先加列
ALTER TABLE kb_chunks ADD COLUMN IF NOT EXISTS embedding vector(1536);

-- HNSW 向量索引（需 pgvector 0.5+）
CREATE INDEX IF NOT EXISTS idx_kb_chunks_embedding ON kb_chunks
    USING hnsw (embedding vector_cosine_ops) WITH (m = 16, ef_construction = 64);

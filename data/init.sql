-- Agent 缂栨帓骞冲彴寤鸿〃鑴氭湰锛圥ostgreSQL 16 + pgvector 0.7锛?-- 鐢?docker-entrypoint-initdb.d 鍦ㄩ娆″惎鍔ㄦ椂鑷姩鎵ц
--
-- 鈿?鏈満 pgAdmin 鑻ユ姤 extension "vector" is not available锛?--    璇存槑鏈畨瑁?pgvector锛岃鏀规墽琛?data/init-core.sql锛堣 tips/pgvector-setup.md锛?
CREATE EXTENSION IF NOT EXISTS vector;

-- ============ Agent 瀹氫箟涓庣増鏈?============

CREATE TABLE IF NOT EXISTS agents (
    id          BIGSERIAL PRIMARY KEY,
    name        VARCHAR(128) NOT NULL UNIQUE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS agent_versions (
    id              BIGSERIAL PRIMARY KEY,
    agent_id        BIGINT NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
    version         INT NOT NULL,
    system_prompt   TEXT NOT NULL DEFAULT '',
    model           VARCHAR(128) NOT NULL,
    temperature     DOUBLE PRECISION NOT NULL DEFAULT 0.7,
    tool_ids        BIGINT[] NOT NULL DEFAULT '{}',
    kb_ids          BIGINT[] NOT NULL DEFAULT '{}',
    mcp_servers     TEXT[] NOT NULL DEFAULT '{}',
    workers         JSONB NOT NULL DEFAULT '[]',      -- supervisor 妯″紡鐨?worker 寮曠敤鍒楄〃
    mode            VARCHAR(16) NOT NULL DEFAULT 'single',  -- single / supervisor
    max_iterations  INT NOT NULL DEFAULT 10,
    status          VARCHAR(16) NOT NULL DEFAULT 'draft',   -- draft / published / archived
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (agent_id, version)
);
CREATE INDEX IF NOT EXISTS idx_agent_versions_agent ON agent_versions(agent_id, status);

-- ============ 宸ュ叿涓?MCP ============

CREATE TABLE IF NOT EXISTS tools (
    id                     BIGSERIAL PRIMARY KEY,
    name                   VARCHAR(128) NOT NULL UNIQUE,
    description            TEXT NOT NULL DEFAULT '',
    type                   VARCHAR(16) NOT NULL,              -- builtin / http / mcp
    schema                 JSONB NOT NULL DEFAULT '{}',       -- JSON Schema 鍏ュ弬瀹氫箟
    endpoint               VARCHAR(512),                      -- http 绫诲瀷鐨勮皟鐢ㄥ湴鍧€
    timeout_ms             INT NOT NULL DEFAULT 10000,
    requires_confirmation  BOOLEAN NOT NULL DEFAULT FALSE,
    idempotency_key        VARCHAR(256),                      -- 骞傜瓑閿ā鏉匡紝闈炲彧璇诲伐鍏烽噸璇曞墠鎻?    read_only              BOOLEAN NOT NULL DEFAULT TRUE,
    created_at             TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS mcp_servers (
    id           BIGSERIAL PRIMARY KEY,
    name         VARCHAR(128) NOT NULL UNIQUE,
    transport    VARCHAR(16) NOT NULL,             -- stdio / streamable_http (sse legacy)
    endpoint     VARCHAR(512) NOT NULL,            -- stdio: 鍛戒护琛? sse: URL
    auth_config  JSONB NOT NULL DEFAULT '{}',
    status       VARCHAR(16) NOT NULL DEFAULT 'inactive',  -- inactive / active / failed
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- ============ 浼氳瘽涓庢秷鎭?============

CREATE TABLE IF NOT EXISTS sessions (
    id             VARCHAR(64) PRIMARY KEY,
    agent_id       BIGINT NOT NULL,
    agent_version  INT NOT NULL,
    user_id        VARCHAR(64) NOT NULL DEFAULT 'anonymous',
    status         VARCHAR(16) NOT NULL DEFAULT 'active',  -- active / closed / error
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_sessions_agent ON sessions(agent_id, created_at DESC);

CREATE TABLE IF NOT EXISTS messages (
    id            BIGSERIAL PRIMARY KEY,
    session_id    VARCHAR(64) NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    role          VARCHAR(16) NOT NULL,      -- user / assistant / tool
    content       TEXT NOT NULL DEFAULT '',
    tool_calls    JSONB,
    tool_results  JSONB,
    token_usage   JSONB,
    trace_id      VARCHAR(64),               -- 鍏宠仈 EvalOps 閾捐矾璇︽儏
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_messages_session ON messages(session_id, id);

-- ============ 鐭ヨ瘑搴?============

CREATE TABLE IF NOT EXISTS knowledge_bases (
    id           BIGSERIAL PRIMARY KEY,
    name         VARCHAR(128) NOT NULL UNIQUE,
    embed_model  VARCHAR(128) NOT NULL DEFAULT 'text-embedding-3-small',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS kb_documents (
    id          BIGSERIAL PRIMARY KEY,
    kb_id       BIGINT NOT NULL REFERENCES knowledge_bases(id) ON DELETE CASCADE,
    title       VARCHAR(512) NOT NULL,
    source      VARCHAR(512) NOT NULL DEFAULT '',
    status      VARCHAR(16) NOT NULL DEFAULT 'pending',  -- pending / processing / done / failed
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_kb_documents_kb ON kb_documents(kb_id, status);

CREATE TABLE IF NOT EXISTS kb_chunks (
    id           BIGSERIAL PRIMARY KEY,
    doc_id       BIGINT NOT NULL REFERENCES kb_documents(id) ON DELETE CASCADE,
    chunk_index  INT NOT NULL,
    content      TEXT NOT NULL,
    embedding    vector(1536),
    tsv          tsvector GENERATED ALWAYS AS (to_tsvector('simple', content)) STORED
);
-- 鍚戦噺妫€绱細HNSW + cosine锛堥噺绾у崄涓?chunk 鍐呬紭浜?IVFFlat 鐨勫彫鍥?寤惰繜鏉冭　锛?CREATE INDEX IF NOT EXISTS idx_kb_chunks_embedding ON kb_chunks
    USING hnsw (embedding vector_cosine_ops) WITH (m = 16, ef_construction = 64);
-- 鍏抽敭璇嶆绱細GIN 鍏ㄦ枃绱㈠紩
CREATE INDEX IF NOT EXISTS idx_kb_chunks_tsv ON kb_chunks USING gin(tsv);
CREATE INDEX IF NOT EXISTS idx_kb_chunks_doc ON kb_chunks(doc_id, chunk_index);

-- ============ 瀹¤ ============

CREATE TABLE IF NOT EXISTS audit_logs (
    id             BIGSERIAL PRIMARY KEY,
    session_id     VARCHAR(64) NOT NULL,
    tool_name      VARCHAR(128) NOT NULL,
    input          JSONB NOT NULL DEFAULT '{}',
    output_digest  VARCHAR(256) NOT NULL DEFAULT '',   -- 杈撳嚭鎽樿锛堝畬鏁寸粨鏋滃缃級
    status         VARCHAR(16) NOT NULL,               -- success / failed / denied / timeout
    duration_ms    BIGINT NOT NULL DEFAULT 0,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_audit_logs_session ON audit_logs(session_id, created_at);

-- ============ 鍐呯疆宸ュ叿绉嶅瓙鏁版嵁 ============

INSERT INTO tools (name, description, type, schema, timeout_ms, read_only) VALUES
('calculator', '璁＄畻鏁板琛ㄨ揪寮忥紝鏀寔 + - * / % ^ 鍜屾嫭鍙枫€傚弬鏁?expression 涓鸿〃杈惧紡瀛楃涓层€?, 'builtin',
 '{"type":"object","properties":{"expression":{"type":"string","description":"鏁板琛ㄨ揪寮忥紝濡?(2+3)*4"}},"required":["expression"]}', 5000, TRUE),
('http_request', '鍙戣捣 HTTP 璇锋眰鑾峰彇鏁版嵁銆備粎鍏佽 GET/HEAD锛岃繑鍥炲搷搴斾綋鏂囨湰锛堟埅鏂?8KB锛夈€?, 'builtin',
 '{"type":"object","properties":{"url":{"type":"string","description":"瀹屾暣 URL"},"method":{"type":"string","enum":["GET","HEAD"],"default":"GET"},"headers":{"type":"object","description":"鍙€夎姹傚ご"}},"required":["url"]}', 15000, TRUE)
ON CONFLICT (name) DO NOTHING;

-- 阶段 6：混合检索内置工具（引擎 BuiltinDefinitions ID=3 对齐；name 唯一）
INSERT INTO tools (name, description, type, schema, timeout_ms, read_only) VALUES
('rag_search', '知识库混合检索（向量+全文+RRF），返回带来源引用的切片。', 'builtin',
 '{"type":"object","properties":{"query":{"type":"string","description":"检索问句"},"top_k":{"type":"integer","description":"返回条数，默认 5","default":5},"kb_ids":{"type":"array","items":{"type":"integer"},"description":"可选；默认使用 Agent 定义中的 kb_ids"}},"required":["query"]}',
 15000, TRUE)
ON CONFLICT (name) DO NOTHING;

-- ---- stage-1 run persistence (from migrations/001_run_persistence.sql) ----

-- 阶段 1：执行协议持久化（可对已有库重复执行）
-- 用法：psql "$POSTGRES_DSN" -f data/migrations/001_run_persistence.sql

-- Agent 发布快照哈希（不可变版本内容指纹）
ALTER TABLE agent_versions
    ADD COLUMN IF NOT EXISTS definition_hash VARCHAR(64) NOT NULL DEFAULT '';

-- ============ Agent 运行（幂等键 = request_id）============

CREATE TABLE IF NOT EXISTS agent_runs (
    id                   VARCHAR(64) PRIMARY KEY,
    request_id           VARCHAR(128) NOT NULL,
    session_id           VARCHAR(64) NOT NULL,
    agent_id             VARCHAR(64) NOT NULL,
    agent_version        INT NOT NULL DEFAULT 0,
    status               VARCHAR(32) NOT NULL DEFAULT 'PENDING',
    definition_snapshot  JSONB NOT NULL DEFAULT '{}',
    definition_hash      VARCHAR(64) NOT NULL DEFAULT '',
    user_message         TEXT NOT NULL DEFAULT '',
    trace_id             VARCHAR(64) NOT NULL DEFAULT '',
    last_event_seq       BIGINT NOT NULL DEFAULT 0,
    error_code           VARCHAR(64) NOT NULL DEFAULT '',
    error_message        TEXT NOT NULL DEFAULT '',
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (request_id)
);
CREATE INDEX IF NOT EXISTS idx_agent_runs_session ON agent_runs(session_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_agent_runs_status ON agent_runs(status, updated_at);

-- ============ 运行事件（at-least-once，按 run_id + event_seq 去重）============

CREATE TABLE IF NOT EXISTS run_events (
    id           BIGSERIAL PRIMARY KEY,
    run_id       VARCHAR(64) NOT NULL REFERENCES agent_runs(id) ON DELETE CASCADE,
    event_seq    BIGINT NOT NULL,
    event_type   VARCHAR(32) NOT NULL,
    data         JSONB NOT NULL DEFAULT '{}',
    agent_name   VARCHAR(128) NOT NULL DEFAULT '',
    run_status   VARCHAR(32) NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (run_id, event_seq)
);
CREATE INDEX IF NOT EXISTS idx_run_events_run_seq ON run_events(run_id, event_seq);

-- ============ 安全检查点（阶段 2 恢复使用；本阶段先建表）============

CREATE TABLE IF NOT EXISTS run_checkpoints (
    id              BIGSERIAL PRIMARY KEY,
    run_id          VARCHAR(64) NOT NULL REFERENCES agent_runs(id) ON DELETE CASCADE,
    checkpoint_seq  BIGINT NOT NULL,
    kind            VARCHAR(32) NOT NULL,
    payload         JSONB NOT NULL DEFAULT '{}',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (run_id, checkpoint_seq)
);

-- ============ 工具调用（阶段 3 完善状态机；本阶段先建表）============

CREATE TABLE IF NOT EXISTS tool_invocations (
    id                VARCHAR(64) PRIMARY KEY,
    run_id            VARCHAR(64) NOT NULL REFERENCES agent_runs(id) ON DELETE CASCADE,
    tool_name         VARCHAR(128) NOT NULL,
    call_id           VARCHAR(128) NOT NULL DEFAULT '',
    status            VARCHAR(32) NOT NULL DEFAULT 'PREPARED',
    idempotency_key   VARCHAR(256),
    arguments         JSONB NOT NULL DEFAULT '{}',
    result_digest     VARCHAR(256) NOT NULL DEFAULT '',
    result_body       TEXT NOT NULL DEFAULT '',
    error_message     TEXT NOT NULL DEFAULT '',
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_tool_invocations_run ON tool_invocations(run_id, created_at);
CREATE INDEX IF NOT EXISTS idx_tool_invocations_status ON tool_invocations(status, updated_at);
CREATE UNIQUE INDEX IF NOT EXISTS idx_tool_invocations_idem
    ON tool_invocations(idempotency_key) WHERE idempotency_key IS NOT NULL AND idempotency_key <> '';

-- ============ 事务 Outbox（阶段 3 同步 etcd；本阶段先建表）============

CREATE TABLE IF NOT EXISTS outbox_events (
    id              BIGSERIAL PRIMARY KEY,
    aggregate_type  VARCHAR(64) NOT NULL,
    aggregate_id    VARCHAR(64) NOT NULL,
    event_type      VARCHAR(64) NOT NULL,
    payload         JSONB NOT NULL DEFAULT '{}',
    status          VARCHAR(16) NOT NULL DEFAULT 'PENDING',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    published_at    TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_outbox_pending ON outbox_events(status, id) WHERE status = 'PENDING';

-- ---- stage-6 rag ingest inbox (from migrations/004_rag_ingest_inbox.sql) ----

ALTER TABLE kb_documents
    ADD COLUMN IF NOT EXISTS external_id VARCHAR(256) NOT NULL DEFAULT '';

CREATE UNIQUE INDEX IF NOT EXISTS idx_kb_documents_kb_external
    ON kb_documents(kb_id, external_id)
    WHERE external_id IS NOT NULL AND external_id <> '';

DROP INDEX IF EXISTS idx_kb_chunks_doc;
CREATE UNIQUE INDEX IF NOT EXISTS idx_kb_chunks_doc ON kb_chunks(doc_id, chunk_index);

CREATE TABLE IF NOT EXISTS ingest_inbox (
    message_id     VARCHAR(128) PRIMARY KEY,
    topic          VARCHAR(128) NOT NULL DEFAULT 'doc.ingest',
    status         VARCHAR(16) NOT NULL DEFAULT 'PROCESSING',
    doc_id         BIGINT,
    chunk_count    INT NOT NULL DEFAULT 0,
    error_message  TEXT NOT NULL DEFAULT '',
    payload_digest VARCHAR(64) NOT NULL DEFAULT '',
    received_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    processed_at   TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_ingest_inbox_status ON ingest_inbox(status, received_at);

-- Aegis Agent Runtime 数据库初始化脚本（PostgreSQL 16 + pgvector）
-- 由 docker-entrypoint-initdb.d 在首次启动空卷时自动执行。
-- 已包含 migrations/001 ~ 006 的全部列与索引，保证与 agent-admin JPA validate 完全对齐。

CREATE EXTENSION IF NOT EXISTS vector;

-- ============ Agent 定义与版本 ============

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
    workers         JSONB NOT NULL DEFAULT '[]',              -- supervisor 模式的 worker 引用快照列表
    mode            VARCHAR(16) NOT NULL DEFAULT 'single',    -- single / supervisor
    max_iterations  INT NOT NULL DEFAULT 10,
    status          VARCHAR(16) NOT NULL DEFAULT 'draft',     -- draft / published / archived
    definition_hash VARCHAR(64) NOT NULL DEFAULT '',          -- 发布时冻结的定义内容 SHA-256 指纹
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (agent_id, version)
);
CREATE INDEX IF NOT EXISTS idx_agent_versions_agent ON agent_versions(agent_id, status);

-- ============ 工具与 MCP ============

CREATE TABLE IF NOT EXISTS tools (
    id                     BIGSERIAL PRIMARY KEY,
    name                   VARCHAR(128) NOT NULL UNIQUE,
    description            TEXT NOT NULL DEFAULT '',
    type                   VARCHAR(16) NOT NULL,              -- builtin / http / mcp
    schema                 JSONB NOT NULL DEFAULT '{}',       -- JSON Schema 入参定义
    endpoint               VARCHAR(512),                      -- http 类型的调用地址
    timeout_ms             INT NOT NULL DEFAULT 10000,
    requires_confirmation  BOOLEAN NOT NULL DEFAULT FALSE,
    idempotency_key        VARCHAR(256),                      -- 幂等键模板，非只读工具重试前提
    read_only              BOOLEAN NOT NULL DEFAULT TRUE,
    auth_secret_ref        VARCHAR(256),                      -- 密钥引用（如 env:TOOL_HTTP_TOKEN），禁止明文入库
    created_at             TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON COLUMN tools.auth_secret_ref IS '密钥引用，如 env:TOOL_HTTP_TOKEN；禁止存明文';

CREATE TABLE IF NOT EXISTS mcp_servers (
    id           BIGSERIAL PRIMARY KEY,
    name         VARCHAR(128) NOT NULL UNIQUE,
    transport    VARCHAR(16) NOT NULL,                        -- stdio / streamable_http (sse legacy)
    endpoint     VARCHAR(512) NOT NULL,                       -- stdio: 命令名; streamable_http: URL
    auth_config  JSONB NOT NULL DEFAULT '{}',
    status       VARCHAR(16) NOT NULL DEFAULT 'inactive',     -- inactive / active / failed
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- ============ 会话与消息 ============

CREATE TABLE IF NOT EXISTS sessions (
    id             VARCHAR(64) PRIMARY KEY,
    agent_id       BIGINT NOT NULL,
    agent_version  INT NOT NULL,
    user_id        VARCHAR(64) NOT NULL DEFAULT 'anonymous',
    status         VARCHAR(16) NOT NULL DEFAULT 'active',     -- active / closed / error
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_sessions_agent ON sessions(agent_id, created_at DESC);

CREATE TABLE IF NOT EXISTS messages (
    id            BIGSERIAL PRIMARY KEY,
    session_id    VARCHAR(64) NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    role          VARCHAR(16) NOT NULL,                       -- user / assistant / tool
    content       TEXT NOT NULL DEFAULT '',
    tool_calls    JSONB,
    tool_results  JSONB,
    token_usage   JSONB,
    trace_id      VARCHAR(64),
    completion_key VARCHAR(192),
    request_key    VARCHAR(128),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_messages_session ON messages(session_id, id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_messages_completion
    ON messages(session_id, completion_key) WHERE completion_key IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS idx_messages_user_request
    ON messages(request_key)
    WHERE role = 'user' AND request_key IS NOT NULL;

-- ============ 知识库与 RAG ============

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
    status      VARCHAR(16) NOT NULL DEFAULT 'pending',       -- pending / processing / done / failed
    external_id VARCHAR(256) NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_kb_documents_kb ON kb_documents(kb_id, status);
CREATE UNIQUE INDEX IF NOT EXISTS idx_kb_documents_kb_external
    ON kb_documents(kb_id, external_id)
    WHERE external_id IS NOT NULL AND external_id <> '';

CREATE TABLE IF NOT EXISTS kb_chunks (
    id           BIGSERIAL PRIMARY KEY,
    doc_id       BIGINT NOT NULL REFERENCES kb_documents(id) ON DELETE CASCADE,
    chunk_index  INT NOT NULL,
    content      TEXT NOT NULL,
    embedding    vector(1536),
    tsv          tsvector GENERATED ALWAYS AS (to_tsvector('simple', content)) STORED
);
-- 向量检索：HNSW + cosine
CREATE INDEX IF NOT EXISTS idx_kb_chunks_embedding ON kb_chunks
    USING hnsw (embedding vector_cosine_ops) WITH (m = 16, ef_construction = 64);
-- 关键词检索：GIN 全文索引
CREATE INDEX IF NOT EXISTS idx_kb_chunks_tsv ON kb_chunks USING gin(tsv);
CREATE UNIQUE INDEX IF NOT EXISTS idx_kb_chunks_doc ON kb_chunks(doc_id, chunk_index);

-- ============ 审计 ============

CREATE TABLE IF NOT EXISTS audit_logs (
    id             BIGSERIAL PRIMARY KEY,
    session_id     VARCHAR(64) NOT NULL,
    tool_name      VARCHAR(128) NOT NULL,
    input          JSONB NOT NULL DEFAULT '{}',
    output_digest  VARCHAR(256) NOT NULL DEFAULT '',
    status         VARCHAR(16) NOT NULL,                      -- success / failed / denied / timeout
    duration_ms    BIGINT NOT NULL DEFAULT 0,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_audit_logs_session ON audit_logs(session_id, created_at);

-- ============ 运行持久化（含 fencing_token） ============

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
    fencing_token        BIGINT NOT NULL DEFAULT 0,           -- 存储层单调 fencing token（Kleppmann 模式）
    error_code           VARCHAR(64) NOT NULL DEFAULT '',
    error_message        TEXT NOT NULL DEFAULT '',
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (request_id)
);
CREATE INDEX IF NOT EXISTS idx_agent_runs_session ON agent_runs(session_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_agent_runs_status ON agent_runs(status, updated_at);

-- ============ 运行事件（at-least-once，按 run_id + event_seq 去重） ============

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

-- ============ 安全检查点 ============

CREATE TABLE IF NOT EXISTS run_checkpoints (
    id              BIGSERIAL PRIMARY KEY,
    run_id          VARCHAR(64) NOT NULL REFERENCES agent_runs(id) ON DELETE CASCADE,
    checkpoint_seq  BIGINT NOT NULL,
    kind            VARCHAR(32) NOT NULL,
    payload         JSONB NOT NULL DEFAULT '{}',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (run_id, checkpoint_seq)
);

-- ============ 工具调用审计状态机 ============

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

-- ============ 事务 Outbox（同步 etcd） ============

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

-- ============ RAG 入库幂等收件箱 ============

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

-- ============ 内置工具种子数据 ============

INSERT INTO tools (name, description, type, schema, timeout_ms, read_only) VALUES
('calculator', '计算数学表达式，支持 + - * / % ^ 和括号。参数 expression 为表达式字符串。', 'builtin',
 '{"type":"object","properties":{"expression":{"type":"string","description":"数学表达式，如 (2+3)*4"}},"required":["expression"]}', 5000, TRUE),
('http_request', '发起 HTTP 请求获取数据。仅允许 GET/HEAD，返回响应体文本（截断 8KB）。', 'builtin',
 '{"type":"object","properties":{"url":{"type":"string","description":"完整 URL"},"method":{"type":"string","enum":["GET","HEAD"],"default":"GET"},"headers":{"type":"object","description":"可选请求头"}},"required":["url"]}', 15000, TRUE),
('rag_search', '知识库混合检索（向量+全文+RRF），返回带来源引用的切片。', 'builtin',
 '{"type":"object","properties":{"query":{"type":"string","description":"检索问句"},"top_k":{"type":"integer","description":"返回条数，默认 5","default":5},"kb_ids":{"type":"array","items":{"type":"integer"},"description":"可选；默认使用 Agent 定义中的 kb_ids"}},"required":["query"]}', 15000, TRUE)
ON CONFLICT (name) DO NOTHING;

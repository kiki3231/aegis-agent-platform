-- Agent 编排平台建表脚本（无需 pgvector，阶段 1-4 够用）
-- 适用：本机 pgAdmin / 标准 PostgreSQL，未安装 vector 扩展时
--
-- 若你已安装 pgvector，可直接用 data/init.sql（含向量检索）
-- 阶段 6 RAG 需要向量时，再执行 data/init-vector-addon.sql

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
    workers         JSONB NOT NULL DEFAULT '[]',
    mode            VARCHAR(16) NOT NULL DEFAULT 'single',
    max_iterations  INT NOT NULL DEFAULT 10,
    status          VARCHAR(16) NOT NULL DEFAULT 'draft',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (agent_id, version)
);
CREATE INDEX IF NOT EXISTS idx_agent_versions_agent ON agent_versions(agent_id, status);

-- ============ 工具与 MCP ============

CREATE TABLE IF NOT EXISTS tools (
    id                     BIGSERIAL PRIMARY KEY,
    name                   VARCHAR(128) NOT NULL UNIQUE,
    description            TEXT NOT NULL DEFAULT '',
    type                   VARCHAR(16) NOT NULL,
    schema                 JSONB NOT NULL DEFAULT '{}',
    endpoint               VARCHAR(512),
    timeout_ms             INT NOT NULL DEFAULT 10000,
    requires_confirmation  BOOLEAN NOT NULL DEFAULT FALSE,
    idempotency_key        VARCHAR(256),
    read_only              BOOLEAN NOT NULL DEFAULT TRUE,
    created_at             TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS mcp_servers (
    id           BIGSERIAL PRIMARY KEY,
    name         VARCHAR(128) NOT NULL UNIQUE,
    transport    VARCHAR(16) NOT NULL,
    endpoint     VARCHAR(512) NOT NULL,
    auth_config  JSONB NOT NULL DEFAULT '{}',
    status       VARCHAR(16) NOT NULL DEFAULT 'inactive',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- ============ 会话与消息 ============

CREATE TABLE IF NOT EXISTS sessions (
    id             VARCHAR(64) PRIMARY KEY,
    agent_id       BIGINT NOT NULL,
    agent_version  INT NOT NULL,
    user_id        VARCHAR(64) NOT NULL DEFAULT 'anonymous',
    status         VARCHAR(16) NOT NULL DEFAULT 'active',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_sessions_agent ON sessions(agent_id, created_at DESC);

CREATE TABLE IF NOT EXISTS messages (
    id            BIGSERIAL PRIMARY KEY,
    session_id    VARCHAR(64) NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    role          VARCHAR(16) NOT NULL,
    content       TEXT NOT NULL DEFAULT '',
    tool_calls    JSONB,
    tool_results  JSONB,
    token_usage   JSONB,
    trace_id      VARCHAR(64),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_messages_session ON messages(session_id, id);

-- ============ 知识库（无向量列，仅关键词检索占位） ============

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
    status      VARCHAR(16) NOT NULL DEFAULT 'pending',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_kb_documents_kb ON kb_documents(kb_id, status);

CREATE TABLE IF NOT EXISTS kb_chunks (
    id           BIGSERIAL PRIMARY KEY,
    doc_id       BIGINT NOT NULL REFERENCES kb_documents(id) ON DELETE CASCADE,
    chunk_index  INT NOT NULL,
    content      TEXT NOT NULL,
    tsv          tsvector GENERATED ALWAYS AS (to_tsvector('simple', content)) STORED
);
CREATE INDEX IF NOT EXISTS idx_kb_chunks_tsv ON kb_chunks USING gin(tsv);
CREATE INDEX IF NOT EXISTS idx_kb_chunks_doc ON kb_chunks(doc_id, chunk_index);

-- ============ 审计 ============

CREATE TABLE IF NOT EXISTS audit_logs (
    id             BIGSERIAL PRIMARY KEY,
    session_id     VARCHAR(64) NOT NULL,
    tool_name      VARCHAR(128) NOT NULL,
    input          JSONB NOT NULL DEFAULT '{}',
    output_digest  VARCHAR(256) NOT NULL DEFAULT '',
    status         VARCHAR(16) NOT NULL,
    duration_ms    BIGINT NOT NULL DEFAULT 0,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_audit_logs_session ON audit_logs(session_id, created_at);

-- ============ 内置工具种子数据 ============

INSERT INTO tools (name, description, type, schema, timeout_ms, read_only) VALUES
('calculator', '计算数学表达式，支持 + - * / % ^ 和括号。参数 expression 为表达式字符串。', 'builtin',
 '{"type":"object","properties":{"expression":{"type":"string","description":"数学表达式，如 (2+3)*4"}},"required":["expression"]}', 5000, TRUE),
('http_request', '发起 HTTP 请求获取数据。仅允许 GET/HEAD，返回响应体文本（截断 8KB）。', 'builtin',
 '{"type":"object","properties":{"url":{"type":"string","description":"完整 URL"},"method":{"type":"string","enum":["GET","HEAD"],"default":"GET"},"headers":{"type":"object","description":"可选请求头"}},"required":["url"]}', 15000, TRUE)
ON CONFLICT (name) DO NOTHING;

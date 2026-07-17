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
    status            VARCHAR(32) NOT NULL DEFAULT 'PREPARED',
    idempotency_key   VARCHAR(256),
    arguments         JSONB NOT NULL DEFAULT '{}',
    result_digest     VARCHAR(256) NOT NULL DEFAULT '',
    error_message     TEXT NOT NULL DEFAULT '',
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_tool_invocations_run ON tool_invocations(run_id, created_at);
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

-- 阶段 3 第一批：工具调用审计列补齐
-- 正向可重复执行（IF NOT EXISTS）

ALTER TABLE tool_invocations
    ADD COLUMN IF NOT EXISTS call_id VARCHAR(128) NOT NULL DEFAULT '';

ALTER TABLE tool_invocations
    ADD COLUMN IF NOT EXISTS result_body TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_tool_invocations_status
    ON tool_invocations(status, updated_at);

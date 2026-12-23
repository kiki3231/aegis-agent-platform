-- 迁移 006：在 agent_runs 表中增加存储层单调 fencing_token，落实 Kleppmann fencing 模式。
-- 正向可重复执行。

ALTER TABLE agent_runs
    ADD COLUMN IF NOT EXISTS fencing_token BIGINT NOT NULL DEFAULT 0;

COMMENT ON COLUMN agent_runs.fencing_token IS '当前持有执行权的 Redis lease 单调递增 fencing token，拒绝旧 owner 滞后写入';

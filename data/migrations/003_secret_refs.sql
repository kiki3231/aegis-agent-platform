-- 阶段 4 第一批：工具凭证仅存引用（env:VAR），禁止明文入库
ALTER TABLE tools
    ADD COLUMN IF NOT EXISTS auth_secret_ref VARCHAR(256);

COMMENT ON COLUMN tools.auth_secret_ref IS '密钥引用，如 env:TOOL_HTTP_TOKEN；禁止存明文';

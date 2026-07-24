-- 演示数据：创建一个可对话的 Agent（在 init.sql 执行后运行）
-- 用法：psql -h localhost -p 5433 -U agent -d agent_platform -f data/seed-demo.sql
-- Supervisor 演示另见：data/seed-stage7-supervisor.sql

INSERT INTO agents (id, name) VALUES (1, 'demo')
ON CONFLICT (name) DO NOTHING;

INSERT INTO agent_versions (
    agent_id, version, system_prompt, model, temperature,
    tool_ids, kb_ids, mcp_servers, mode, max_iterations, status
) VALUES (
    1, 1,
    '你是一个有帮助的助手。需要计算时使用 calculator 工具；需要查网页时使用 http_request（仅 GET）。',
    'deepseek-chat', 0.7,
    ARRAY[1, 2]::bigint[], ARRAY[]::bigint[], ARRAY[]::text[],
    'single', 10, 'published'
)
ON CONFLICT (agent_id, version) DO UPDATE SET status = 'published';

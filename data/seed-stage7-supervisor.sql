-- 阶段 7 演示场景种子：运维助手 + 竞品调研助手（Supervisor-Worker）
-- 前置：deploy/init.sql（或 data/init.sql）已执行；可选先跑 data/seed-demo.sql
-- 用法：
--   psql -h localhost -p 5433 -U agent -d agent_platform -f data/seed-stage7-supervisor.sql
--
-- Agent ID 约定（避开 id=1 的单 Agent demo）：
--   10 ops-log-analyst          (Worker)
--   11 ops-incident-suggester   (Worker)
--   12 ops-assistant            (Supervisor)
--   13 research-fetcher         (Worker)
--   14 research-writer          (Worker)
--   15 competitor-research      (Supervisor)
--
-- 说明：workers 内嵌 definition 快照（与发布冻结后形态一致）；Worker mode 均为 single。

BEGIN;

-- ---------- Workers: 运维 ----------
INSERT INTO agents (id, name) VALUES
    (10, 'ops-log-analyst'),
    (11, 'ops-incident-suggester')
ON CONFLICT (name) DO NOTHING;

-- 同步序列，避免后续 SERIAL 冲突
SELECT setval(pg_get_serial_sequence('agents', 'id'), GREATEST((SELECT MAX(id) FROM agents), 15));

INSERT INTO agent_versions (
    agent_id, version, system_prompt, model, temperature,
    tool_ids, kb_ids, mcp_servers, workers, mode, max_iterations, status, definition_hash
) VALUES (
    10, 1,
    '你是运维日志/指标分析 Worker。根据任务描述分析错误率、延迟或日志片段；需要计算时用 calculator；需要拉取公开状态页时可用 http_request（仅 GET）。输出简洁结论与证据，不要编造未提供的数据。',
    'deepseek-chat', 0.3,
    ARRAY[1, 2]::bigint[], ARRAY[]::bigint[], ARRAY[]::text[],
    '[]'::jsonb, 'single', 6, 'published', 'stage7-seed-ops-log-analyst-v1'
)
ON CONFLICT (agent_id, version) DO UPDATE SET
    system_prompt = EXCLUDED.system_prompt,
    tool_ids = EXCLUDED.tool_ids,
    mode = 'single',
    workers = '[]'::jsonb,
    status = 'published',
    definition_hash = EXCLUDED.definition_hash;

INSERT INTO agent_versions (
    agent_id, version, system_prompt, model, temperature,
    tool_ids, kb_ids, mcp_servers, workers, mode, max_iterations, status, definition_hash
) VALUES (
    11, 1,
    '你是故障处置建议 Worker。根据已有症状与分析结果，给出分级处置步骤（立即/短期/跟进），标注假设与风险。不要调用危险操作；不要再委派其他 Agent。',
    'deepseek-chat', 0.4,
    ARRAY[]::bigint[], ARRAY[]::bigint[], ARRAY[]::text[],
    '[]'::jsonb, 'single', 4, 'published', 'stage7-seed-ops-incident-v1'
)
ON CONFLICT (agent_id, version) DO UPDATE SET
    system_prompt = EXCLUDED.system_prompt,
    tool_ids = EXCLUDED.tool_ids,
    mode = 'single',
    workers = '[]'::jsonb,
    status = 'published',
    definition_hash = EXCLUDED.definition_hash;

-- ---------- Supervisor: 运维助手 ----------
INSERT INTO agents (id, name) VALUES (12, 'ops-assistant')
ON CONFLICT (name) DO NOTHING;

INSERT INTO agent_versions (
    agent_id, version, system_prompt, model, temperature,
    tool_ids, kb_ids, mcp_servers, workers, mode, max_iterations, status, definition_hash
) VALUES (
    12, 1,
    '你是运维助手 Supervisor。把复杂运维问题拆成子任务：用 delegate_to_log_analyst 做指标/日志分析，用 delegate_to_incident_suggester 生成处置建议；最后汇总为可执行答复。不要自己假装执行 Worker 能力；Worker 失败时根据结构化 observation 说明并降级回答。',
    'deepseek-chat', 0.5,
    ARRAY[]::bigint[], ARRAY[]::bigint[], ARRAY[]::text[],
    '[
      {
        "agent_id": "10",
        "agent_version": 1,
        "name": "log_analyst",
        "description": "分析日志、错误率、延迟等运维指标，可计算与只读 HTTP 拉取",
        "definition": {
          "system_prompt": "你是运维日志/指标分析 Worker。根据任务描述分析错误率、延迟或日志片段；需要计算时用 calculator；需要拉取公开状态页时可用 http_request（仅 GET）。输出简洁结论与证据，不要编造未提供的数据。",
          "model": "deepseek-chat",
          "temperature": 0.3,
          "tool_ids": [1, 2],
          "kb_ids": [],
          "mcp_servers": [],
          "mode": "single",
          "max_iterations": 6,
          "workers": []
        }
      },
      {
        "agent_id": "11",
        "agent_version": 1,
        "name": "incident_suggester",
        "description": "基于分析结果给出故障分级处置建议",
        "definition": {
          "system_prompt": "你是故障处置建议 Worker。根据已有症状与分析结果，给出分级处置步骤（立即/短期/跟进），标注假设与风险。不要调用危险操作；不要再委派其他 Agent。",
          "model": "deepseek-chat",
          "temperature": 0.4,
          "tool_ids": [],
          "kb_ids": [],
          "mcp_servers": [],
          "mode": "single",
          "max_iterations": 4,
          "workers": []
        }
      }
    ]'::jsonb,
    'supervisor', 8, 'published', 'stage7-seed-ops-assistant-v1'
)
ON CONFLICT (agent_id, version) DO UPDATE SET
    system_prompt = EXCLUDED.system_prompt,
    workers = EXCLUDED.workers,
    mode = 'supervisor',
    status = 'published',
    definition_hash = EXCLUDED.definition_hash;

-- ---------- Workers: 竞品调研 ----------
INSERT INTO agents (id, name) VALUES
    (13, 'research-fetcher'),
    (14, 'research-writer')
ON CONFLICT (name) DO NOTHING;

INSERT INTO agent_versions (
    agent_id, version, system_prompt, model, temperature,
    tool_ids, kb_ids, mcp_servers, workers, mode, max_iterations, status, definition_hash
) VALUES (
    13, 1,
    '你是资料抓取 Worker。仅使用 http_request（GET/HEAD）获取公开网页摘要线索；对失败/超时如实报告。不要登录、不要提交表单、不要再委派。',
    'deepseek-chat', 0.2,
    ARRAY[2]::bigint[], ARRAY[]::bigint[], ARRAY[]::text[],
    '[]'::jsonb, 'single', 5, 'published', 'stage7-seed-research-fetcher-v1'
)
ON CONFLICT (agent_id, version) DO UPDATE SET
    system_prompt = EXCLUDED.system_prompt,
    tool_ids = EXCLUDED.tool_ids,
    mode = 'single',
    workers = '[]'::jsonb,
    status = 'published',
    definition_hash = EXCLUDED.definition_hash;

INSERT INTO agent_versions (
    agent_id, version, system_prompt, model, temperature,
    tool_ids, kb_ids, mcp_servers, workers, mode, max_iterations, status, definition_hash
) VALUES (
    14, 1,
    '你是竞品对比撰写 Worker。根据已收集材料输出结构化对比（定位/功能/定价线索/优劣势/信息缺口）。材料不足时明确标注未知，禁止臆造。不要再委派。',
    'deepseek-chat', 0.5,
    ARRAY[]::bigint[], ARRAY[]::bigint[], ARRAY[]::text[],
    '[]'::jsonb, 'single', 4, 'published', 'stage7-seed-research-writer-v1'
)
ON CONFLICT (agent_id, version) DO UPDATE SET
    system_prompt = EXCLUDED.system_prompt,
    tool_ids = EXCLUDED.tool_ids,
    mode = 'single',
    workers = '[]'::jsonb,
    status = 'published',
    definition_hash = EXCLUDED.definition_hash;

-- ---------- Supervisor: 竞品调研助手 ----------
INSERT INTO agents (id, name) VALUES (15, 'competitor-research')
ON CONFLICT (name) DO NOTHING;

INSERT INTO agent_versions (
    agent_id, version, system_prompt, model, temperature,
    tool_ids, kb_ids, mcp_servers, workers, mode, max_iterations, status, definition_hash
) VALUES (
    15, 1,
    '你是竞品调研助手 Supervisor。先用 delegate_to_fetcher 收集公开资料线索，再用 delegate_to_writer 产出对比报告并汇总。遵守单层委派；Worker 返回 error observation 时说明缺口，不要假装已检索。',
    'deepseek-chat', 0.5,
    ARRAY[]::bigint[], ARRAY[]::bigint[], ARRAY[]::text[],
    '[
      {
        "agent_id": "13",
        "agent_version": 1,
        "name": "fetcher",
        "description": "只读 HTTP 抓取公开网页线索",
        "definition": {
          "system_prompt": "你是资料抓取 Worker。仅使用 http_request（GET/HEAD）获取公开网页摘要线索；对失败/超时如实报告。不要登录、不要提交表单、不要再委派。",
          "model": "deepseek-chat",
          "temperature": 0.2,
          "tool_ids": [2],
          "kb_ids": [],
          "mcp_servers": [],
          "mode": "single",
          "max_iterations": 5,
          "workers": []
        }
      },
      {
        "agent_id": "14",
        "agent_version": 1,
        "name": "writer",
        "description": "根据材料撰写竞品对比报告",
        "definition": {
          "system_prompt": "你是竞品对比撰写 Worker。根据已收集材料输出结构化对比（定位/功能/定价线索/优劣势/信息缺口）。材料不足时明确标注未知，禁止臆造。不要再委派。",
          "model": "deepseek-chat",
          "temperature": 0.5,
          "tool_ids": [],
          "kb_ids": [],
          "mcp_servers": [],
          "mode": "single",
          "max_iterations": 4,
          "workers": []
        }
      }
    ]'::jsonb,
    'supervisor', 8, 'published', 'stage7-seed-competitor-research-v1'
)
ON CONFLICT (agent_id, version) DO UPDATE SET
    system_prompt = EXCLUDED.system_prompt,
    workers = EXCLUDED.workers,
    mode = 'supervisor',
    status = 'published',
    definition_hash = EXCLUDED.definition_hash;

COMMIT;

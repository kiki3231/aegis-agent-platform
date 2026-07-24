# 阶段 7 演示：Supervisor-Worker

> 演示场景数据与话术。能力边界以代码与测试为准；不宣称未实测的 30s RTO / 500 并发 / 检索 p95 / 生产 Recall@5。

## 场景一览

| Agent ID | 名称 | 角色 | 委派工具 |
| --- | --- | --- | --- |
| 10 | `ops-log-analyst` | Worker | — |
| 11 | `ops-incident-suggester` | Worker | — |
| 12 | `ops-assistant` | Supervisor | `delegate_to_log_analyst`, `delegate_to_incident_suggester` |
| 13 | `research-fetcher` | Worker | — |
| 14 | `research-writer` | Worker | — |
| 15 | `competitor-research` | Supervisor | `delegate_to_fetcher`, `delegate_to_writer` |

种子脚本：[`data/seed-stage7-supervisor.sql`](../../data/seed-stage7-supervisor.sql)

## 准备

```powershell
# 基础设施已按 README 启动后：
psql -h localhost -p 5433 -U agent -d agent_platform -f data/seed-stage7-supervisor.sql
```

确认 Admin / Engine 已启动，且 JWT 可用（见 `.env.example`）。

## 演示 A：运维助手

**目标：** Supervisor 拆分「分析 → 处置建议」，Worker 失败时返回结构化 observation。

示例提问（对 `agentId=12`）：

> 过去 15 分钟 API 错误率从 0.2% 升到 3.5%，P99 从 180ms 升到 900ms。请分析可能原因并给出处置建议。

预期行为（有真实 LLM 时）：

1. Supervisor 调用 `delegate_to_log_analyst`（独立上下文，仅 task）
2. 再调用 `delegate_to_incident_suggester`
3. 汇总答复；若 Worker 超时/失败，工具结果为 JSON：`{"status":"error","worker":"...","error_code":"..."}`

无 Key / Mock LLM 时：可用 Engine 单测覆盖委派注入与失败 observation，不要求本场景 E2E 出完整自然语言。

## 演示 B：竞品调研助手

**目标：** 单层委派「抓取 → 撰写」；Worker 不可再 `delegate_to_*`。

示例提问（对 `agentId=15`）：

> 对比两款 Agent 平台在工具生态与恢复能力上的公开表述差异，输出结构化对比，并标明信息缺口。

预期行为：

1. `delegate_to_fetcher`（可只读 HTTP）
2. `delegate_to_writer` 生成对比
3. Supervisor 汇总；嵌套委派不会出现在 Worker 工具列表中

## 验收锚点（与计划对齐）

- Worker 无法再次委派（运行时剥离 `workers` / `mode=supervisor`）
- 并发 Worker 受 `MAX_CONCURRENT_WORKERS` 限制
- Worker 超时以 observation 返回，不泄漏并发槽位（`AcquireWorker`/`ReleaseWorker`）

## 相关代码

- Engine：`agent-engine/internal/agent/{runner,delegate,limits}.go`
- Admin：发布冻结 `WorkerSnapshotSupport`；Chat 下发 `ChatCommandService.parseWorkers`

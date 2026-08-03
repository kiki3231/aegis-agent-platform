# 阶段 9 第一批工作笔记（审查点）

**日期：** 2026-08-03  
**分支：** `feat/stage-9-interview`  
**工作树：** `.worktrees/phase-9-interview`  
**基线：** `origin/main` = `a73e516`（PR [#26](https://github.com/kiki3231/aegis-agent-platform/pull/26) 交接文档已合入）

> 本文件是**第一批审查笔记**，不是整阶段 baseline。  
> **未写** `docs/reports/stage-9-baseline.md`；演示稿 / 简历正文 / 高频追问 **未做**（留后续批）。

## 计划审查（执行前）

- 阶段 9 任务 1–3 的文档化部分适合首批；任务 4–5（5/15 分钟演示、简历与追问）依赖本批索引，故后置——合理。
- 风险：材料若混入未测数字会污染面试叙事；本批用「已验证 / 禁止宣称」双表约束。
- README 仍偏旧（未列齐 RAG/Supervisor 等）——**本批未改**，避免与「只写实测」文档工作混杂；建议后续批单独修订。

## 本批交付

1. **架构 / 时序 / 故障图**（PlantUML）
   - `docs/architecture/README.md`
   - `docs/architecture/overview.md`
   - `docs/architecture/sequences.md`（Chat、lease、恢复+SSE、委派、UNKNOWN）
   - `docs/architecture/fault-model.md`（对齐故障演练清单）
2. **ADR 起步**
   - Accepted：`0001` 自研 ReAct；`0002` at-least-once
   - Draft 骨架：`0003` Go+Java；`0004` PG 事件事实源
   - 索引：`docs/adr/README.md`
3. **证据归档索引**
   - `docs/interview/evidence-index.md`（主张→路径；压测速查；禁止宣称表）

## 未纳入本批（有意延期）

| 项 | 原因 |
| --- | --- |
| 5 / 15 分钟演示流程 | 计划任务 4；依赖本批图示与索引审查 |
| 简历项目描述 + 高频追问 | 计划任务 5 |
| ADR 0003 / 0004 升 Accepted | 骨架已立，细节表待补 |
| `stage-9-baseline.md` | 整阶段验收后才写 |
| 更新根 README「当前真实能力」 | 单独文档批，避免范围膨胀 |

## 验证结果（本批）

本批为**纯文档**，未改 Go/Java 代码。

| 检查 | 结果 |
| --- | --- |
| 工作树基于 `origin/main` (`a73e516`) | 是 |
| 分支 `feat/stage-9-interview` 隔离于 `.worktrees/phase-9-interview` | 是 |
| 材料中是否出现未测 30s RTO / 生产 Recall@5 / 检索 p95 / 多小时无泄漏 / 托管云 SLA / exactly-once 成果表述 | **否**（均在禁止表或 Draft 警示中） |
| 500 并发提及是否带 Mock/Compose/短跑/延迟 | **是**（evidence-index + 故障模型） |
| 硬约束（自研 ReAct / Worker 禁再委派 / at-least-once / Redis fail-closed / UNKNOWN 禁盲重试） | 图示与 ADR 均写明 |

未跑全量 `go test` / `mvn verify`（无代码变更）。若审查要求，可在下一批前补跑。

## 约束复查

保留自研 ReAct；Worker 禁止再委派；at-least-once；Redis fail-closed；UNKNOWN 禁止盲目重试。

## 建议下一动作（待你审查后）

1. 审阅图示与 ADR 措辞是否可开 PR（或先改再提交）  
2. 第二批候选：补全 ADR 0003/0004；撰写 5/15 分钟演示流程；起草简历条目（严格引用 evidence-index）  
3. 第三批候选：高频追问答案；视需要修订 README；全部完成后写 `stage-9-baseline.md`

## 审查点

**准备好接受反馈。** 请指示：文档是否需要修改、是否提交并开 PR、或直接进入第二批。

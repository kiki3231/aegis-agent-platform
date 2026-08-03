# 架构与可靠性图示（阶段 9）

面试与交接用图示入口。内容以代码、baseline、演练/压测记录为准；**不写未实测数字**。

| 文档 | 内容 |
| --- | --- |
| [overview.md](./overview.md) | 系统分层架构（控制面 / 执行面 / 数据面 / 观测） |
| [sequences.md](./sequences.md) | Chat、lease、恢复、Supervisor 委派关键时序 |
| [fault-model.md](./fault-model.md) | 故障模型（对照 `docs/drills/fault-drill-checklist.md`） |

渲染：Markdown Viewer（PlantUML fence）或兼容 PlantUML 的预览器。

## 硬约束（图示与话术共用）

- 保留自研 ReAct；非外部工作流引擎
- Worker **禁止**再委派（单层 Supervisor→Worker）
- 事件语义：**at-least-once**（不承诺 exactly-once）
- Redis：**fail-closed**（无锁不执行）
- 工具结果 **UNKNOWN**：禁止盲目重试，需人工对账

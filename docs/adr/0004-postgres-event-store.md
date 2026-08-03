# ADR 0004：PostgreSQL 作为运行事件事实源

- **状态：** Draft（阶段 9 第一批骨架；下一批补表级职责与 RPO 表述边界）  
- **日期：** 2026-07-29  
- **关联：** `agent_runs` / `run_events` / `run_checkpoints` / `tool_invocations`；ADR 0002

## Context

需要跨实例恢复与审计对账。候选：

- 仅 Redis / 内存：快但不作事实源（重启与 failover 不可靠）
- 仅日志文件：难查询、难与 Admin 事务一致
- **PostgreSQL**：已有配置库、支持事务与后续 pgvector

事件投递仍是 at-least-once；「事件 RPO」类表述必须区分 **已持久化事件** 与 **未落库的内存缓冲**，且未做正式混沌计量前不得写成生产 SLA。

## Decision（草案）

- **PostgreSQL 是运行事件与检查点的持久化事实源**  
- Redis 仅租约 / 限流 / 去重辅助，**不作** run 事件真相  
- etcd 仅工具目录；Kafka 仅 RAG 异步入库  
- 关键写路径：创建 run、追加 `run_events`、保存 checkpoint、工具审计，以 PG 成功为准  
- 逻辑备份恢复已有本机演练（D7）；**不等于**托管云 RPO/RTO SLA

## Consequences（待补全）

- 正面：接管实例可从 DB 重放事件与加载检查点  
- 负面：PG 故障时 Chat 应失败可见（D6 正式演练仍开放）  
- 待写：表职责矩阵、与 Outbox 同事务边界、禁止把「设计上事件 RPO=0」写成已测生产指标

## 下一步（非本批）

1. 表级读写者（Admin vs Engine）矩阵  
2. 与 ADR 0002 交叉引用「重复事件 / 去重」  
3. 将状态升为 Accepted

# ADR 0004：PostgreSQL 作为运行事件事实源

- **状态：** Accepted  
- **日期：** 2026-08-04（阶段 9 第二批定稿；表结构贯穿阶段 1–6）  
- **关联：** ADR 0002（at-least-once）；`data/init-core.sql`；D7 备份演练

## Context

跨实例恢复与工具审计需要对账「发生过什么」。候选存储：

| 方案 | 问题 |
| --- | --- |
| 仅 Redis / 内存 | 快，但重启与 failover 后不可靠，不能作事实源 |
| 仅日志文件 | 难查询，难与 Admin 事务 / Outbox 一致 |
| **PostgreSQL** | 已有配置库；支持事务、唯一约束与后续 pgvector |

事件投递语义仍是 **at-least-once**（ADR 0002）。任何「事件 RPO」表述必须区分：**已提交到 PG 的事件** vs **进程内尚未落库的缓冲**；未做托管云混沌计量前，**不得**写成生产 RPO/RTO SLA。

## Decision

1. **PostgreSQL 是运行事件、检查点与工具审计的持久化事实源**  
2. **Redis** 仅租约 / 限流 / 幂等去重辅助，**不作** run 事件真相；故障 **fail-closed**  
3. **etcd** 仅动态工具目录；**Kafka** 仅 RAG 异步入库（失败不得被描述为已影响核心 Chat 的实测结论，除非有演练记录）  
4. 关键写路径以 PG 事务成功为准：创建 `agent_runs`、追加 `run_events`、保存 `run_checkpoints`、更新 `tool_invocations`  
5. 本机逻辑备份恢复有证据（D7）；**不等于**托管云备份 SLA

### 表级职责矩阵

| 表 / 对象 | 主写 | 主读 | 备注 |
| --- | --- | --- | --- |
| `agents` / `agent_versions` / `tools` / `mcp_servers` | Admin | Admin；发布快照经 gRPC 给 Engine | 配置面 |
| `sessions` / `messages` | Admin | Admin | 用户请求全局身份预留，最终回答按运行身份、工具事件按运行与序号幂等写入 |
| `outbox_events` | Admin（与配置变更同事务） | `OutboxPublisher` → etcd | 最终一致 |
| `agent_runs` | Engine | Engine；Admin 完成物化；运维查询 | `UNIQUE(request_id)` 幂等建 run |
| `run_events` | Engine | Engine 重放；Admin 完成物化和 SSE | `UNIQUE(run_id, event_seq)`；客户端按 seq 去重 |
| `run_checkpoints` | Engine | Engine 接管恢复 | `pre_llm` / `post_llm` / `pre_tool` / `post_tool` |
| `tool_invocations` | Engine | Engine / 对账 | 幂等键唯一索引；UNKNOWN 禁盲重试 |
| `knowledge_bases` / `kb_documents` | Admin；ingest 更新文档处理状态 | Admin；ingest；Engine `rag_search` | Admin 原子写入 pending 后发布任务 |
| `kb_chunks` / `ingest_inbox` | ingest | ingest；Engine `rag_search` | Compose 已包含 `ingest` 服务，提供 `:9093/healthz` |
| Redis lease / 去重键 | Engine / Admin 锁 | 同左 | 非事件 SoT |
| etcd 工具节点 | OutboxPublisher | Engine watcher | 目录，非 run 历史 |

Admin 先验证会话权限及 Agent，使用可空 request_key 全局预留用户请求身份，并只读检查已有运行的 request 绑定与原始输入。为补齐普通完成或恢复后的最终回答和工具历史，只读查询相同 `request_id`、已授权的 `session_id` 和 `agent_id` 对应的 `SUCCEEDED` 运行，以及同一运行的顶层 `done`、`tool_call` 和 `tool_result`。工具事件在最终回答前按序物化，并以运行与事件序号去重。运行写入仍归 Engine 所有。共享库读取权限是这条补齐路径的部署前提，旧库升级和混跑限制见 [007–009 迁移说明](../runbooks/message-completions-upgrade.md)。

### 与 at-least-once 的交叉（ADR 0002）

- 同一 `event_seq` 重放是预期内行为；消费方去重  
- 从检查点恢复允许重做安全点；副作用靠幂等键与 UNKNOWN 规则收敛  
- **不承诺 exactly-once**

### RPO 表述边界（强制）

| 可说 | 不可说 |
| --- | --- |
| 已提交的 `run_events` 以 PG 为真相；本机 pg_dump/restore 探针一致 | 「生产事件 RPO=0 已验证」 |
| 设计目标：关键路径先落库再对外认为「已发生」 | 「托管云 PITR / RTO 达标」 |
| D6（PG 不可用）期望失败可见 | 「D6 正式演练已完成」（清单仍开放） |

## Consequences

### 正面

- 接管实例可从 DB 重放事件并加载最近检查点  
- 审计与工具对账有稳定主键 / 幂等键  
- 与 Admin 配置库同引擎，本地 Compose 拓扑简单

### 负面 / 成本

- PG 不可用时创建 run / 追加事件应失败可见，不能假装成功  
- 写入放大（每步事件 + 检查点）需靠索引与清理策略后续治理  
- 向量检索与运行事件同库，资源隔离是后续课题（当前本机可接受）

### 验证锚点

- 表结构见 [init-core.sql](../../data/init-core.sql)
- SSE 续传和 transcript 幂等验证见 [本轮诊断和证据](../reviews/admin-console-contracts-20261227.md)
- 备份恢复见 [操作说明](../runbooks/postgres-backup-restore.md)
- 故障模型见 [故障视图](../architecture/fault-model.md)

# ADR 0003：Go 执行面 + Java 控制面边界

- **状态：** Accepted  
- **日期：** 2026-08-04（阶段 9 第二批定稿；实现贯穿阶段 0–7）  
- **关联：** `agent-admin` / `agent-engine` / `proto`；ADR 0001 / 0004；`docs/architecture/overview.md`

## Context

仓库已存在 Java 管理面与 Go 执行引擎。需要固定边界，避免：

- 控制面嵌入执行状态机，或执行面承担业务 CRUD / 鉴权入口
- 双语言重复实现 lease、事件存储或工具目录
- 联调时职责漂移导致「两边都能改、两边都不负责」

## Decision

| 平面 | 语言 | 职责 |
| --- | --- | --- |
| 控制面 | Java (Spring Boot) | HTTP API、JWT/RBAC、Agent CRUD/发布冻结、SSE 入口、事务 Outbox→etcd、会话/消息落库 |
| 执行面 | Go | gRPC Chat、自研 ReAct、lease+fencing、checkpoint、工具/MCP/RAG、单层委派、恢复扫描 |
| 契约 | Protobuf (`proto/`) | `request_id` / `run_id` / `event_seq` / `resume_from_seq`、定义快照、流式事件 |

**原则：** 配置与流量入口在 Java；运行时状态机与租约在 Go；PostgreSQL 为共享事实源（表权责见 ADR 0004）。

### 包 / 类对照（择要）

| 关注点 | Java（控制面） | Go（执行面） |
| --- | --- | --- |
| Chat 编排 | `ChatBridgeService` → `ChatCommandService` / `ChatGrpcClient` / `ChatSseRelay` | `internal/server` gRPC Chat；`internal/agent.Runner` |
| 鉴权 | `security.JwtService`、`PlatformRole` | 不对外暴露业务 REST；信任内部 gRPC 调用方 |
| Agent 配置 | `AgentService`、`AgentController`；发布冻结定义/Worker/工具快照 | 仅消费 gRPC 下发的 `AgentDefinition` / Workers |
| 工具目录 | `ToolRegistryService` / `McpServerService` + `OutboxPublisher` | `internal/tool/etcdstore` watch；`internal/tool/mcp` Attach |
| 租约 | Admin session 锁（Redis，fail-closed） | `internal/lease` run owner + fencing |
| 运行持久化 | 不写运行状态、`run_events` 或 checkpoint，只读成功运行与顶层 DONE 以幂等补齐 `messages` | `internal/runstore`、`internal/toolinv` |
| 恢复 | SSE `Last-Event-ID` → `resumeFromSeq`，按权威运行身份物化最终回答 | `internal/recovery` + checkpoint 续跑 |
| 观测 | Actuator；OTel 客户端侧 | `internal/otelx`、`internal/metrics`；`/readyz` 依赖 lease Ping |

### 禁止跨越

1. Java **不得**实现 ReAct 步骤机或持有 run owner lease  
2. Go **不得**提供 Agent CRUD / JWT 登录类业务 HTTP API  
3. Redis **不得**作为 run 事件真相（见 ADR 0004）  
4. Worker 再委派规则在 Go Runner 强制（`allowDelegate=false`），不依赖 Admin 运行时补救  

### 传输与 TLS（如实表述）

| 项 | 现状 |
| --- | --- |
| Compose 默认 Admin→Engine gRPC | **明文**（经 Envoy LB `:50050` 或直连） |
| 可选 TLS | Admin：`agent.engine.tls.enabled`（默认 `false`）+ trust cert；Engine：`internal/grpctls` |
| 未做 | Envoy TLS 终结、生产 CA 轮换、默认强制 mTLS |

简历 / 演示：**可写「可选 gRPC TLS」**；**勿写「生产级 mTLS 已落地」**。

## Consequences

### 正面

- 语言优势对齐：Java 生态做管理面与 SSE；Go 做长连接执行与并发工具调用  
- 契约清晰，面试可画「控制面 / 执行面」而不混淆  
- Outbox→etcd 与执行面 watch 解耦，配置最终一致不阻塞 Chat 热路径设计

### 负面 / 成本

- 本地需同时维护 JDK/Maven 与 Go 工具链  
- proto 变更需双边生成与兼容测试  
- 默认明文 gRPC 适合本机演示，上生产前必须单独补传输安全

### 验证锚点

- Chat 编排与权限验证见 [本轮诊断和证据](../reviews/admin-console-contracts-20261227.md)
- 可选 TLS 见 [证书接线说明](../../deploy/certs/README.md)
- 架构图见 [系统架构总览](../architecture/overview.md)

# ADR 0003：Go 执行面 + Java 控制面边界

- **状态：** Draft（阶段 9 第一批骨架；下一批补决策细节与接口清单）  
- **日期：** 2026-07-29  
- **关联：** `agent-admin` / `agent-engine` / `proto`；路线图「架构方案」

## Context

仓库已存在 Java 管理面与 Go 执行引擎。需要固定边界，避免：

- 控制面嵌入执行状态机，或执行面承担业务 CRUD / 鉴权入口
- 双语言重复实现 lease、事件存储或工具目录

## Decision（草案）

| 平面 | 语言 | 职责 |
| --- | --- | --- |
| 控制面 | Java (Spring Boot) | HTTP API、JWT/RBAC、Agent CRUD/发布、SSE 入口、事务 Outbox→etcd、会话消息落库 |
| 执行面 | Go | gRPC Chat、自研 ReAct、lease/fencing、checkpoint、工具/MCP/RAG、委派、恢复扫描 |
| 契约 | Protobuf | `request_id` / `run_id` / `event_seq` / `resume_from_seq` 等 |

**原则：** 配置与流量入口在 Java；运行时状态机与租约在 Go；PostgreSQL 为双方共享事实源（表权责在后续 ADR 0004 细化）。

## Consequences（待补全）

- 正面：语言优势对齐（Java 生态做管理面；Go 做长连接与并发执行）
- 负面：本地需同时维护两套工具链；联调依赖 Compose / proto 生成
- 待写：具体包/类边界表、禁止跨越的调用、TLS/明文默认值说明

## 下一步（非本批）

1. 列出 Admin 包与 Engine 包对照表  
2. 标注 Compose 默认明文 gRPC 与可选 TLS  
3. 将状态升为 Accepted

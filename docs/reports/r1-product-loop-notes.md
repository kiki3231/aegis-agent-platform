# R1 产品链路闭环 — 工作笔记（审查点）

**日期：** 2026-08-14  
**分支：** `feat/r1-product-loop`  
**基线：** `feat/r0-credibility-fix` = `cdc86d2`（R0 待合入）；`main` = `026be35`  
**依据：** `docs/_internal/roadmap-2026-08-12.md` §四

> 本文件是 **R1 审查笔记**，不是新阶段 baseline。停在此处等待人工确认后再合入。

## 目标是否达成

| 项 | 验收 | 结论 |
| --- | --- | --- |
| R1-1 CancelSession / ConfirmToolCall REST | Admin unary gRPC 端点 + RBAC DEVELOPER+；调试页可确认/取消 | **代码与单测达成** |
| R1-2 ReAct 中间态落库 | `TOOL_CALL`/`TOOL_RESULT` 写入 `messages`；`buildHistory` 回放 assistant(tool_calls)+tool | **单测达成** |
| R1-3 RAG 入库链路 | 上传 API 落 `kb_documents` + Kafka `doc.ingest`；Compose 挂 `ingest`；演示文档 | **代码达成**；Compose 端到端上传未在本批墙钟实跑 |
| R1-4 proto 漂移防护 | `make proto-java` + CI `Proto Drift` 容器内再生并 diff | **配置达成**；本机中文路径不跑再生 |

## 本批交付

### R1-1 HITL REST

- `POST /api/v1/sessions/{id}/cancel` → gRPC `CancelSession`
- `POST /api/v1/chat/confirm` → gRPC `ConfirmToolCall`
- RBAC：DEVELOPER / ADMIN（`SecurityConfig` + `RoleMatrixTest`）
- `debug.html`：批准/拒绝按钮与取消会话

### R1-2 中间态落库

- `ChatBridgeService` 在非续传路径把引擎事件交给 `ChatCommandService.persistReactEvent`
- `TOOL_CALL` → assistant + OpenAI 形 `tool_calls` JSON；同轮连续调用合并为一条 assistant
- `TOOL_RESULT` → tool 消息；`tool_call_id` 从 `tool_results.call_id` 回放
- 单测：`ChatCommandServiceHistoryTest.twoToolRoundsReplayFullToolSequence`

### R1-3 RAG 入库

- `POST /api/v1/knowledge-bases`、`POST /api/v1/knowledge-bases/{id}/documents`（仅 Markdown）
- 先写 `kb_documents`（`pending`）再投递 Kafka；Kafka 失败返回 503，可用同一 `externalId` 重试
- Compose 服务 `ingest`（`:9093/healthz`），默认 `EMBED_MODE=mock`
- 演示：`docs/demos/r1-rag-ingest.md` + 夹具 `docs/demos/fixtures/r1-lease.md`

### R1-4 proto 漂移

- `make proto` / `make proto-java`（需 `PROTOC_GEN_GRPC_JAVA`）
- CI job `Proto Drift`：protoc 29.3 + protoc-gen-go v1.36.11 + protoc-gen-go-grpc v1.6.2 + protoc-gen-grpc-java 1.64.1
- 说明：`tips/maven-proto.md`

## 验证结果

| 命令 / 动作 | 结果 |
| --- | --- |
| `mvn --batch-mode clean test`（agent-admin） | **通过** Tests run: 35，Failures: 0（2026-08-14） |
| `docker compose -f deploy/docker-compose.yml config --quiet` | **通过** |
| Compose 实跑：上传 → ingest `done` → Chat 引用 | **未跑**（步骤在演示文档；待审查时按文档执行） |
| 本机 `make proto` | **未跑**（中文路径；交给 CI） |

## 有意延期

1. PDF / Word 解析（路线图暂缓）。
2. ingest 未暴露 Prometheus `/metrics`（仅 `/healthz`）。
3. `make verify` 加 `-race`（R2）。
4. 未把 R0 合入 `main`；本分支基于 R0 提交。

## 约束复查

保留自研 ReAct；Worker 禁止再委派；at-least-once（Kafka Inbox 防重 chunk）；Redis fail-closed；UNKNOWN 禁止盲目重试；PostgreSQL 为事实源。

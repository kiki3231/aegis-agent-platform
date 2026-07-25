# 阶段 8 第一批工作笔记（审查点）

**日期：** 2026-07-26  
**分支：** `feat/stage-8-validation`  
**工作树：** `.worktrees/phase-8-validation`  
**基线：** 阶段 7 已合入 `main`（PR [#20](https://github.com/kiki3231/aegis-agent-platform/pull/20)）；见 `docs/reports/stage-7-baseline.md`

> 本文件是**第一批审查笔记**，不是整阶段 baseline。勿据此宣称阶段 8 验收完成。

## 本批交付

1. **契约 / 集成缺口**
   - Go bufconn gRPC Chat 契约：`agent-engine/internal/server/grpc_chat_contract_test.go`
     - `event_seq` 单调、`request_id` 终态幂等重放、`resume_from_seq`、Redis fail-closed
   - Postgres Testcontainers（`//go:build integration`）：`agent-engine/internal/runstore/postgres_integration_test.go`
   - Java SSE 契约：`ChatSseRelayTest` + `sseIdForEventSeq`（与 `Last-Event-ID` 对齐）

2. **故障演练**
   - 清单：`docs/drills/fault-drill-checklist.md`
   - 可自动化子集：Redis fail-closed 单测 + `scripts/drills/redis-interrupt.ps1`
   - 半自动：`scripts/drills/engine-failover.ps1`（不自动宣称 30s RTO）

3. **压测脚手架**
   - `agent-engine/cmd/loadtest` + `docs/loadtest/README.md` + 结果模板
   - 默认从 50 并发起步；未跑满不写 500

## 验证结果（本批，2026-07-26）

| 命令 | 结果 |
| --- | --- |
| `go test ./...`（agent-engine，默认不含 integration tag） | 通过 |
| `go test -tags=integration ./internal/runstore/ -run TestPostgresStoreContract` | 通过（Testcontainers Postgres） |
| `mvn test`（agent-admin） | Tests run: 25，Failures: 0 |
| `docker compose ... config --quiet` | 通过 |
| 压测/500/30s RTO | **未跑满**，无简历数字 |

## 明确未宣称

- 未实测 30s RTO / 500 并发 / 检索 p95 / 生产 Recall@5
- 未完成 K8s Deployment/PDB、PG 备份恢复 runbook（后续批）
- 真实模型 E2E 非本批强制项

## 约束复查

保留自研 ReAct；Worker 禁止再委派；at-least-once；Redis fail-closed；UNKNOWN 禁止盲目重试。

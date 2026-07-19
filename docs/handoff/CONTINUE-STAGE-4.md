# 会话交接：进入阶段 4

> 新窗口请先读本文件，再读计划与阶段报告。不要把延期项写成已完成。

**保存日期：** 2026-07-20  
**仓库：** https://github.com/kiki3231/aegis-agent-platform（私有）  
**本地路径：** `E:\工作相关\项目\project1-agent`  
**阶段 3 分支：** `feat/stage-3-tool-reliability`（见 PR；合并后主干会前进）

---

## 一句话状态

阶段 0 / 1 / 2 已在 `main`（阶段 2 = PR #13）。阶段 3（工具可靠性与控制面一致性）**代码与自动化验收已完成**，见 `docs/reports/stage-3-baseline.md`。  
下一步是 **阶段 4：安全、过载保护与可观测性**（JWT/RBAC、gRPC TLS、LLM 退避熔断、四级限流、有界队列、OTel、Prometheus/Grafana）。

---

## 必读文档（按顺序）

1. `docs/handoff/CONTINUE-STAGE-4.md`（本文件）
2. `docs/plans/2026-07-15-agent-platform-bat-roadmap.md`（执行检查点 + 阶段 4 任务/验收）
3. `docs/reports/stage-3-baseline.md`
4. `docs/reports/stage-2-baseline.md`
5. `docs/reports/stage-1-baseline.md`
6. `docs/reports/stage-0-baseline.md`
7. `CONTRIBUTING.md`

---

## 已完成（有证据，可写进简历）

| 阶段 | 要点 |
| --- | --- |
| 0 | CI、版本固定、Compose、README 区分已实现/规划中 |
| 1 | 协议字段、`RunStatus`、run 表、`request_id` 幂等、`event_seq`、`definition_hash` |
| 2 | Redis lease+fencing（fail-closed）；checkpoint；SSE `Last-Event-ID`；ReAct 显式步骤；ChatBridge 拆分；readiness/恢复扫描；Compose 双 Engine+Envoy |
| 3 | `tool_invocations` 审计；PREPARED…UNKNOWN；幂等键+Redis/PG 去重；Outbox→etcd；etcd watch revision/compaction；`httpsafe` SSRF |

**阶段 3 关键路径：**

- Go：`internal/toolinv`、`internal/tool/httpsafe`、`tool/executor`、`tool/etcdstore/watcher`
- Java：`OutboxEventEntity` / `OutboxPublisher`；`ToolRegistryService` 同事务入队
- SQL：`data/migrations/002_tool_invocations_audit.sql`

---

## 明确未完成 / 禁止宣称

- **未实测** kill owner 后 30s RTO 端到端计时
- **未实测** 500 并发压测
- **无** JWT / RBAC、内部 gRPC TLS、LLM 熔断与四级限流、OTel 闭环（阶段 4）
- **无** MCP / RAG / Supervisor（阶段 5+）
- Schema 仅为基础子集；DNS rebinding 为 Dial 二次校验缓解
- 不承诺 exactly-once；简历不写未实测的“500 并发”或“30s RTO 已测过”

---

## 协作约定（新窗口必须遵守）

1. **技能：** `executing-plans`；开干前 `using-git-worktrees`；每批验收后停等人审（或按用户指示整阶段后推送）。
2. **分支：** 不直接在 `main` 开发。示例：`feat/stage-4-security-observability`，worktree：`.worktrees/phase-4-security-observability`。
3. **流程：** 功能分支 → PR → CI → squash 合并 → 删分支；写 `docs/reports/stage-N-baseline.md` 再宣布阶段完成。
4. **Dependabot：** 已禁用，勿重新打开批量自动 PR。
5. **语义：** 保留自研 ReAct；at-least-once；Redis fail-closed；UNKNOWN 禁止盲目重试；副作用不确定时人工对账。
6. **语言：** 对用户用简体中文。

---

## 阶段 4 启动清单

在新窗口对 Agent 说：

> 读 `docs/handoff/CONTINUE-STAGE-4.md` 和计划中的阶段 4，使用 executing-plans + git worktree，从最新 main 创建 `feat/stage-4-security-observability`，执行阶段 4 第一批任务。

**建议第一批（默认）：**

1. JWT + ADMIN / DEVELOPER / VIEWER 角色
2. 内部 gRPC TLS（或明确延期到可测证书方案）+ Secret 仅存引用
3. LLM 429/5xx 退避与熔断骨架

**验收锚点（计划原文，整阶段）：**

- 日志和 trace 不包含 API Key、Token 或敏感工具参数
- LLM 故障不会触发重试风暴
- 过载时快速拒绝，不持续创建 goroutine 或线程

---

## 常用命令

```powershell
# 确认阶段 3 已合入后同步主干
git checkout main
git pull --ff-only origin main

# 隔离 worktree
git worktree add .worktrees/phase-4-security-observability -b feat/stage-4-security-observability

# 验证
cd agent-engine; gofmt -l .; go vet ./...; go test ./...
cd ..\agent-admin; mvn --batch-mode --no-transfer-progress verify
docker compose -f deploy\docker-compose.yml config --quiet
```

---

## 新窗口首条提示词（可复制）

```text
请先阅读 docs/handoff/CONTINUE-STAGE-4.md 与 docs/plans/2026-07-15-agent-platform-bat-roadmap.md 的阶段 4。
确认阶段 3 PR 已 squash 合入 main 后，使用 executing-plans + git worktree，从最新 main 创建 feat/stage-4-security-observability，执行阶段 4 第一批任务（JWT/RBAC、gRPC TLS 或证书方案、LLM 退避熔断骨架），完成后停在审查点。
遵守：保留自研 ReAct；at-least-once；Redis fail-closed；UNKNOWN 禁止盲目重试；不把延期项写成已完成；不宣称未实测的 30s RTO / 500 并发。
```

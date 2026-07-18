# 会话交接：进入阶段 3

> 新窗口请先读本文件，再读计划与阶段报告。不要把延期项写成已完成。

**保存日期：** 2026-07-19  
**仓库：** https://github.com/kiki3231/aegis-agent-platform（私有）  
**本地路径：** `E:\工作相关\项目\project1-agent`  
**阶段 2 分支：** `feat/stage-2-ha-recovery`（见 PR；合并后主干会前进）

---

## 一句话状态

阶段 0 / 1 已在 `main`。阶段 2（跨实例恢复与流式续传）**代码与自动化验收已完成**，见 `docs/reports/stage-2-baseline.md`。  
下一步是 **阶段 3：工具可靠性与控制面一致性**（审计、工具状态机、幂等、Outbox、etcd watch、SSRF）。

---

## 必读文档（按顺序）

1. `docs/handoff/CONTINUE-STAGE-3.md`（本文件）
2. `docs/plans/2026-07-15-agent-platform-bat-roadmap.md`（执行检查点 + 阶段 3 任务/验收）
3. `docs/reports/stage-2-baseline.md`（阶段 2 证据与缺口）
4. `docs/reports/stage-1-baseline.md`
5. `docs/reports/stage-0-baseline.md`
6. `CONTRIBUTING.md`

---

## 已完成（有证据，可写进简历）

| 阶段 | 要点 |
| --- | --- |
| 0 | CI、版本固定、Compose、README 区分已实现/规划中 |
| 1 | 协议字段、`RunStatus`、run 表、`request_id` 幂等、`event_seq`、`definition_hash` |
| 2 | Redis lease+fencing（fail-closed）；checkpoint；SSE `Last-Event-ID`；ReAct 显式步骤；ChatBridge 拆分；readiness/恢复扫描；Compose 双 Engine+Envoy |

**阶段 2 关键路径：**

- Go：`internal/lease`、`internal/recovery`、`internal/health`、`planner` 步骤机 + checkpoint、`runstore` checkpoint API、`server/grpc` 租约门控
- Java：`ChatController` Last-Event-ID；`service/chat/*` 拆分；session lock fail-closed
- Deploy：`engine-a` / `engine-b` / `engine-lb`；`deploy/envoy-engine.yaml`

---

## 明确未完成 / 禁止宣称

- **未实测** kill owner 后 30s RTO 端到端计时（Compose 已就绪，可在阶段 8 或阶段 3 前补演练）
- **无** 工具 PostgreSQL 审计闭环、工具调用状态机（PREPARED…）、幂等键模板
- **无** 事务 Outbox → etcd、compaction 后全量同步
- **无** 远程 HTTP 工具完整 SSRF/DNS rebinding 防护
- **无** MCP / RAG / Supervisor / OTel
- 不承诺 exactly-once；简历不写未实测的“500 并发”或“30s RTO 已测过”

---

## 协作约定（新窗口必须遵守）

1. **技能：** `executing-plans`；开干前 `using-git-worktrees`；每批验收后停等人审。
2. **分支：** 不直接在 `main` 开发。示例：`feat/stage-3-tool-reliability`，worktree：`.worktrees/phase-3-tool-reliability`。
3. **流程：** 功能分支 → PR → CI → squash 合并 → 删分支；写 `docs/reports/stage-N-baseline.md` 再宣布阶段完成。
4. **Dependabot：** 已禁用，勿重新打开批量自动 PR。
5. **语义：** 保留自研 ReAct；at-least-once；Redis fail-closed；副作用工具不确定时人工对账。
6. **语言：** 对用户用简体中文。

---

## 阶段 3 启动清单

在新窗口对 Agent 说：

> 读 `docs/handoff/CONTINUE-STAGE-3.md` 和计划中的阶段 3，使用 executing-plans + git worktree，从最新 main 创建 `feat/stage-3-tool-reliability`，执行阶段 3 第一批任务。

**建议第一批（默认）：**

1. 工具审计写入 PostgreSQL（`tool_invocations`）
2. 工具调用状态：PREPARED / RUNNING / SUCCEEDED / FAILED / UNKNOWN
3. 幂等键模板 + Redis/PG 去重骨架（含 HTTP `Idempotency-Key` 透传准备）

**验收锚点（计划原文，整阶段）：**

- 重放相同幂等工具调用 1000 次，实际副作用一次
- DB 成功、etcd 失败后最终一致（Outbox）
- etcd compact 后工具目录自动恢复
- 工具调用与审计对账完整率 100%

---

## 常用命令

```powershell
# 确认阶段 2 已合入后同步主干
git checkout main
git pull --ff-only origin main

# 隔离 worktree
git worktree add .worktrees/phase-3-tool-reliability -b feat/stage-3-tool-reliability

# 验证
cd agent-engine; gofmt -l .; go vet ./...; go test ./...
cd ..\agent-admin; mvn --batch-mode --no-transfer-progress verify
docker compose -f deploy\docker-compose.yml config --quiet

# 双 Engine（可选）
docker compose -f deploy\docker-compose.yml up -d redis postgres etcd engine-a engine-b engine-lb
$env:AGENT_ENGINE_GRPC_TARGET = "localhost:50050"
```

---

## 新窗口首条提示词（可复制）

```text
请先阅读 docs/handoff/CONTINUE-STAGE-3.md 与 docs/plans/2026-07-15-agent-platform-bat-roadmap.md 的阶段 3。
使用 executing-plans + git worktree，从最新 main 创建 feat/stage-3-tool-reliability，执行阶段 3 第一批任务（工具审计落库、工具调用状态机、幂等键骨架），完成后停在审查点。
遵守：保留自研 ReAct；at-least-once；Redis fail-closed；UNKNOWN 禁止盲目重试；不把延期项写成已完成。
```

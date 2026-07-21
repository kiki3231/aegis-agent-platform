# 会话交接：进入阶段 5（MCP）

> 新窗口请先读本文件，再读计划与阶段报告。不要把延期项写成已完成。

**保存日期：** 2026-07-22  
**仓库：** https://github.com/kiki3231/aegis-agent-platform（私有）  
**本地路径：** `E:\工作相关\项目\project1-agent`  
**阶段 4 已合入：** PR [#15](https://github.com/kiki3231/aegis-agent-platform/pull/15) + [#16](https://github.com/kiki3231/aegis-agent-platform/pull/16)（见 `docs/reports/stage-4-baseline.md`）

---

## 一句话状态

阶段 0–4 已在 `main`（阶段 4 = 安全/过载 + OTel/Tempo/Grafana 闭环联调）。  
下一步是 **阶段 5：MCP 接入**（官方 Go SDK、stdio / Streamable HTTP、命名 `mcp__server__tool`、demo Server 与契约测试）。

---

## 必读文档（按顺序）

1. `docs/handoff/CONTINUE-STAGE-5.md`（本文件）
2. `docs/plans/2026-07-15-agent-platform-bat-roadmap.md`（执行检查点 + 阶段 5 任务/验收）
3. `docs/reports/stage-4-baseline.md`
4. `docs/reports/stage-3-baseline.md`（及 stage-2/1/0）
5. `CONTRIBUTING.md`

---

## 已完成（有证据，可写进简历）

| 阶段 | 要点 |
| --- | --- |
| 0 | CI、版本固定、Compose、README 区分已实现/规划中 |
| 1 | 协议字段、`RunStatus`、run 表、`request_id` 幂等、`event_seq`、`definition_hash` |
| 2 | Redis lease+fencing（fail-closed）；checkpoint；SSE `Last-Event-ID`；ReAct 显式步骤；ChatBridge 拆分；readiness/恢复扫描；Compose 双 Engine+Envoy |
| 3 | `tool_invocations` 审计；PREPARED…UNKNOWN；幂等键+Redis/PG 去重；Outbox→etcd；etcd watch；`httpsafe` SSRF |
| 4 | JWT/RBAC；可选 gRPC TLS + Secret 引用；LLM 退避熔断；四级限流；有界队列；OTel→Collector→Tempo；Prometheus/Grafana provisioning；本机按 `run.id` 联调 |

---

## 明确未完成 / 禁止宣称

- **未实测** kill owner 后 30s RTO 端到端计时
- **未实测** 500 并发压测
- **无** MCP / RAG / Supervisor（阶段 5+）
- Compose 默认明文 gRPC；无 Envoy TLS 终结 / 生产 CA 轮换
- 限流 user 维暂用 session_id；`rag.search` 仅为 OTel 命名占位
- 不承诺 exactly-once；简历不写未实测的「500 并发」或「30s RTO 已测过」

---

## 协作约定（新窗口必须遵守）

1. **技能：** `executing-plans`；开干前 `using-git-worktrees`；每批验收后停等人审（或按用户指示整阶段后推送）。
2. **分支：** 不直接在 `main` 开发。示例：`feat/stage-5-mcp`，worktree：`.worktrees/phase-5-mcp`。
3. **流程：** 功能分支 → PR → CI → squash 合并 → 删分支；写 `docs/reports/stage-N-baseline.md` 再宣布阶段完成。
4. **Dependabot：** 已禁用，勿重新打开批量自动 PR。
5. **语义：** 保留自研 ReAct；at-least-once；Redis fail-closed；UNKNOWN 禁止盲目重试；副作用不确定时人工对账。
6. **语言：** 对用户用简体中文。

---

## 阶段 5 启动清单

在新窗口对 Agent 说：

> 读 `docs/handoff/CONTINUE-STAGE-5.md` 和计划中的阶段 5，使用 executing-plans + git worktree，从最新 main 创建 `feat/stage-5-mcp`，执行阶段 5 第一批任务。

**建议第一批（默认）：**

1. 接入官方 MCP Go SDK（稳定版）
2. stdio transport + 进程拉起/健康检查骨架
3. 工具命名统一为 `mcp__server__tool`，并入现有 Registry/Executor（遵守 UNKNOWN 禁盲目重试）

**验收锚点（计划原文，整阶段）：**

- 动态接入 MCP Server 无需重启 Engine
- 断线、崩溃、超时和协议不兼容均有确定结果

---

## 常用命令

```powershell
git checkout main
git pull --ff-only origin main

git worktree add .worktrees/phase-5-mcp -b feat/stage-5-mcp

cd agent-engine; gofmt -l .; go vet ./...; go test ./...
cd ..\agent-admin; mvn --batch-mode --no-transfer-progress verify
docker compose -f deploy\docker-compose.yml config --quiet
```

---

## 新窗口首条提示词（可复制）

```text
请先阅读 docs/handoff/CONTINUE-STAGE-5.md 与 docs/plans/2026-07-15-agent-platform-bat-roadmap.md 的阶段 5。
确认阶段 4（PR #15+#16）已合入 main 且已有 stage-4-baseline 后，使用 executing-plans + git worktree，从最新 main 创建 feat/stage-5-mcp，执行阶段 5 第一批任务（官方 MCP Go SDK、stdio transport 骨架、mcp__server__tool 命名并入 Registry），完成后停在审查点。
遵守：保留自研 ReAct；at-least-once；Redis fail-closed；UNKNOWN 禁止盲目重试；不把延期项写成已完成；不宣称未实测的 30s RTO / 500 并发。
```

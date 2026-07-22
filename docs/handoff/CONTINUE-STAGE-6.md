# 会话交接：进入阶段 6（RAG）

> 新窗口请先读本文件，再读计划与阶段报告。不要把延期项写成已完成。

**保存日期：** 2026-07-23  
**仓库：** https://github.com/kiki3231/aegis-agent-platform（私有）  
**本地路径：** `E:\工作相关\项目\project1-agent`  
**阶段 5：** PR [#18](https://github.com/kiki3231/aegis-agent-platform/pull/18)（见 `docs/reports/stage-5-baseline.md`；合入 main 后以 squash commit 为准）

---

## 一句话状态

阶段 0–5 代码已在分支/即将合入 `main`（阶段 5 = 官方 MCP SDK + stdio/HTTP + 熔断 + Admin/etcd 动态目录）。  
下一步是 **阶段 6：RAG 混合检索 MVP**（`agent-ingest`、切片、pgvector、RRF、评估集）。

---

## 必读文档（按顺序）

1. `docs/handoff/CONTINUE-STAGE-6.md`（本文件）
2. `docs/plans/2026-07-15-agent-platform-bat-roadmap.md`（执行检查点 + 阶段 6 任务/验收）
3. `docs/reports/stage-5-baseline.md`
4. `docs/reports/stage-4-baseline.md`（及 stage-3/2/1/0）
5. `CONTRIBUTING.md`

---

## 已完成（有证据，可写进简历）

| 阶段 | 要点 |
| --- | --- |
| 0 | CI、版本固定、Compose、README 区分已实现/规划中 |
| 1 | 协议字段、`RunStatus`、run 表、`request_id` 幂等、`event_seq`、`definition_hash` |
| 2 | Redis lease+fencing（fail-closed）；checkpoint；SSE 续传；ReAct 显式步骤；双 Engine+Envoy |
| 3 | `tool_invocations`；UNKNOWN 禁重试；Outbox→etcd；`httpsafe` SSRF |
| 4 | JWT/RBAC；可选 gRPC TLS；LLM 熔断；四级限流；OTel→Tempo；Grafana |
| 5 | 官方 go-sdk v1.6.1；stdio / Streamable HTTP；`mcp__server__tool`；Supervise 熔断；Admin/Outbox/etcd 动态 Attach；MCP Prometheus 指标；demo server |

---

## 明确未完成 / 禁止宣称

- **未实测** kill owner 后 30s RTO 端到端计时
- **未实测** 500 并发压测
- **无** RAG / Supervisor（阶段 6+）
- 阶段 5 **未做** Admin→etcd→Engine 本机长稳 E2E 计时
- Compose 默认明文 gRPC；无 Envoy TLS 终结 / 生产 CA 轮换
- 限流 user 维暂用 session_id；`rag.search` 仅为 OTel 命名占位（阶段 6 落地）
- 不承诺 exactly-once；简历不写未实测的「500 并发」或「30s RTO 已测过」

---

## 协作约定（新窗口必须遵守）

1. **技能：** `executing-plans`；开干前 `using-git-worktrees`；每批验收后停等人审。
2. **分支：** 不直接在 `main` 开发。示例：`feat/stage-6-rag`，worktree：`.worktrees/phase-6-rag`。
3. **流程：** 功能分支 → PR → CI → squash 合并 → 删分支；写 `docs/reports/stage-N-baseline.md` 再宣布阶段完成。
4. **Dependabot：** 已禁用，勿重新打开批量自动 PR。
5. **语义：** 保留自研 ReAct；at-least-once；Redis fail-closed；UNKNOWN 禁止盲目重试；副作用不确定时人工对账。
6. **语言：** 对用户用简体中文。

---

## 阶段 6 启动清单

在新窗口对 Agent 说：

> 读 `docs/handoff/CONTINUE-STAGE-6.md` 和计划中的阶段 6，确认阶段 5 已合入 main 且已有 stage-5-baseline 后，使用 executing-plans + git worktree，从最新 main 创建 `feat/stage-6-rag`，执行阶段 6 第一批任务。

**建议第一批（默认）：**

1. 新建 `agent-ingest` 骨架，消费 Kafka `doc.ingest`
2. Outbox/Inbox 防重复入库
3. Markdown 基础解析 + 标题感知切片（PDF/Word 可放后续批）

**验收锚点（计划原文，整阶段）：**

- 重复 Kafka 消息不重复生成 chunk
- 10 万 chunk 下检索 p95 小于 300ms（未测前勿宣称）
- Recall@5 目标不低于 0.80（评估集未建前勿宣称）

---

## 常用命令

```powershell
git checkout main
git pull --ff-only origin main

git worktree add .worktrees/phase-6-rag -b feat/stage-6-rag

cd agent-engine; gofmt -l .; go vet ./...; go test ./...
cd ..\agent-admin; mvn --batch-mode --no-transfer-progress verify
docker compose -f deploy\docker-compose.yml config --quiet
```

---

## 新窗口首条提示词（可复制）

```text
请先阅读 docs/handoff/CONTINUE-STAGE-6.md 与 docs/plans/2026-07-15-agent-platform-bat-roadmap.md 的阶段 6。
确认阶段 5 已合入 main 且已有 stage-5-baseline 后，使用 executing-plans + git worktree，从最新 main 创建 feat/stage-6-rag，执行阶段 6 第一批任务（agent-ingest 骨架、Kafka doc.ingest 消费、Outbox/Inbox 防重、Markdown 切片），完成后停在审查点。
遵守：保留自研 ReAct；at-least-once；Redis fail-closed；UNKNOWN 禁止盲目重试；不把延期项写成已完成；不宣称未实测的 30s RTO / 500 并发 / 检索 p95 / Recall@5。
```

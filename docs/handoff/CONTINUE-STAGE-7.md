# 会话交接：进入阶段 7（Supervisor-Worker）

> 新窗口请先读本文件，再读计划与阶段报告。不要把延期项写成已完成。

**保存日期：** 2026-07-24  
**仓库：** https://github.com/kiki3231/aegis-agent-platform（私有）  
**本地路径：** `E:\工作相关\项目\project1-agent`  
**阶段 6：** PR [#19](https://github.com/kiki3231/aegis-agent-platform/pull/19)（见 `docs/reports/stage-6-baseline.md`；合入 main 后以 squash commit 为准）

---

## 一句话状态

阶段 0–6 代码在 `main` / 待合入 PR：阶段 6 = `agent-ingest` + Embedding/pgvector + `rag_search`（RRF）+ 100 条评估夹具。  
下一步是 **阶段 7：Supervisor-Worker**（单层委派、预算、超时、演示场景）。

---

## 必读文档（按顺序）

1. `docs/handoff/CONTINUE-STAGE-7.md`（本文件）
2. `docs/plans/2026-07-15-agent-platform-bat-roadmap.md`（执行检查点 + 阶段 7 任务/验收）
3. `docs/reports/stage-6-baseline.md`
4. `docs/reports/stage-6-rag-eval-fixture.md`
5. `docs/reports/stage-5-baseline.md`（及更早 baseline）
6. `CONTRIBUTING.md`

---

## 已完成（有证据，可写进简历）

| 阶段 | 要点 |
| --- | --- |
| 0 | CI、版本固定、Compose、README 区分已实现/规划中 |
| 1 | 协议字段、`RunStatus`、run 表、`request_id` 幂等、`event_seq`、`definition_hash` |
| 2 | Redis lease+fencing（fail-closed）；checkpoint；SSE 续传；ReAct 显式步骤；双 Engine+Envoy |
| 3 | `tool_invocations`；UNKNOWN 禁重试；Outbox→etcd；`httpsafe` SSRF |
| 4 | JWT/RBAC；可选 gRPC TLS；LLM 熔断；四级限流；OTel→Tempo；Grafana |
| 5 | 官方 go-sdk v1.6.1；stdio / Streamable HTTP；`mcp__server__tool`；Supervise 熔断；Admin/Outbox/etcd 动态 Attach |
| 6 | `agent-ingest`；Inbox/Outbox；Markdown 切片；Embedding→pgvector；`rag_search`（向量+全文+RRF+引用）；100 条固定评估夹具 |

---

## 明确未完成 / 禁止宣称

- **未实测** kill owner 后 30s RTO 端到端计时
- **未实测** 500 并发压测
- **未实测** 10 万 chunk 检索 p95
- **未宣称** 生产 Recall@5≥0.80（离线夹具 ≈0.72 / Mock，见 fixture 报告）
- PDF/Word 解析；Admin→Kafka 生产端；Compose 未挂 ingest 服务
- Compose 默认明文 gRPC；无 Envoy TLS 终结 / 生产 CA 轮换
- 限流 user 维暂用 session_id
- **无** Supervisor-Worker（阶段 7）
- 不承诺 exactly-once；简历不写未实测的「500 并发」「30s RTO」「p95&lt;300ms」

---

## 协作约定（新窗口必须遵守）

1. **技能：** `executing-plans`；开干前 `using-git-worktrees`；每批验收后停等人审。
2. **分支：** 不直接在 `main` 开发。示例：`feat/stage-7-supervisor`，worktree：`.worktrees/phase-7-supervisor`。
3. **流程：** 功能分支 → PR → CI → squash 合并 → 删分支；写 `docs/reports/stage-N-baseline.md` 再宣布阶段完成。
4. **Dependabot：** 已禁用，勿重新打开批量自动 PR。
5. **语义：** 保留自研 ReAct；at-least-once；Redis fail-closed；UNKNOWN 禁止盲目重试；副作用不确定时人工对账；Worker **禁止再委派**。
6. **语言：** 对用户用简体中文。

---

## 阶段 7 启动清单

在新窗口对 Agent 说：

> 读 `docs/handoff/CONTINUE-STAGE-7.md` 和计划中的阶段 7，确认阶段 6 已合入 main 且已有 stage-6-baseline 后，使用 executing-plans + git worktree，从最新 main 创建 `feat/stage-7-supervisor`，执行阶段 7 第一批任务。

**建议第一批（默认）：**

1. Worker 作为 `delegate_to_xxx` 工具暴露给 Supervisor
2. Worker 独立上下文；只允许一层委派（禁止嵌套）
3. 总 token / 总超时 / 最大并发 Worker 硬限制骨架

**验收锚点（计划原文，整阶段）：**

- Worker 无法再次委派
- 并发 Worker 不突破预算
- Worker 超时不造成资源泄漏

---

## 常用命令

```powershell
git checkout main
git pull --ff-only origin main

git worktree add .worktrees/phase-7-supervisor -b feat/stage-7-supervisor

cd agent-engine; gofmt -l .; go vet ./...; go test ./...
cd ..\agent-ingest; gofmt -l .; go vet ./...; go test ./...
cd ..\agent-admin; mvn --batch-mode --no-transfer-progress verify
docker compose -f deploy\docker-compose.yml config --quiet
```

---

## 新窗口首条提示词（可复制）

```text
请先阅读 docs/handoff/CONTINUE-STAGE-7.md 与 docs/plans/2026-07-15-agent-platform-bat-roadmap.md 的阶段 7。
确认阶段 6 已合入 main 且已有 stage-6-baseline 后，使用 executing-plans + git worktree，从最新 main 创建 feat/stage-7-supervisor，执行阶段 7 第一批任务（delegate_to_xxx、单层委派、预算/超时骨架），完成后停在审查点。
遵守：保留自研 ReAct；Worker 禁止再委派；at-least-once；Redis fail-closed；UNKNOWN 禁止盲目重试；不把延期项写成已完成；不宣称未实测的 30s RTO / 500 并发 / 检索 p95 / 生产 Recall@5。
```

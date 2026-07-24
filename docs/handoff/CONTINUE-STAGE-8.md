# 会话交接：进入阶段 8（系统验证与部署）

> 新窗口请先读本文件，再读计划与阶段报告。不要把延期项写成已完成。

**保存日期：** 2026-07-25  
**仓库：** https://github.com/kiki3231/aegis-agent-platform（私有）  
**本地路径：** `E:\工作相关\项目\project1-agent`  
**阶段 7：** PR [#20](https://github.com/kiki3231/aegis-agent-platform/pull/20)（见 `docs/reports/stage-7-baseline.md`；合入 main 后以 squash commit 为准）

---

## 一句话状态

阶段 0–7 代码在 `main` / 待合入 PR：阶段 7 = Supervisor `delegate_to_*`、单层委派、预算骨架、发布冻结、运维/竞品演示种子。  
下一步是 **阶段 8：系统验证与部署**（契约/E2E、故障演练、阶梯压测、K8s、备份恢复）。

---

## 必读文档（按顺序）

1. `docs/handoff/CONTINUE-STAGE-8.md`（本文件）
2. `docs/plans/2026-07-15-agent-platform-bat-roadmap.md`（执行检查点 + 阶段 8 任务/验收）
3. `docs/reports/stage-7-baseline.md`
4. `docs/demos/stage-7-supervisor.md`
5. `docs/reports/stage-6-baseline.md`（及更早 baseline）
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
| 6 | `agent-ingest`；Inbox/Outbox；Markdown 切片；Embedding→pgvector；`rag_search`（RRF+引用）；100 条评估夹具 |
| 7 | `delegate_to_*`；单层委派；token/超时/并发骨架；发布冻结 Worker；结构化 observation；运维/竞品演示种子 |

---

## 明确未完成 / 禁止宣称

- **未实测** kill owner 后 30s RTO 端到端计时
- **未实测** 500 并发压测
- **未实测** 10 万 chunk 检索 p95
- **未宣称** 生产 Recall@5≥0.80（离线夹具 ≈0.72 / Mock）
- PDF/Word 解析；Admin→Kafka 生产端；Compose 未挂 ingest 服务
- Compose 默认明文 gRPC；无 Envoy TLS 终结 / 生产 CA 轮换
- 限流 user 维暂用 session_id
- 不承诺 exactly-once；简历不写未实测的「500 并发」「30s RTO」「p95&lt;300ms」

---

## 协作约定（新窗口必须遵守）

1. **技能：** `executing-plans`；开干前 `using-git-worktrees`；每批验收后停等人审。
2. **分支：** 不直接在 `main` 开发。示例：`feat/stage-8-validation`，worktree：`.worktrees/phase-8-validation`。
3. **流程：** 功能分支 → PR → CI → squash 合并 → 删分支；写 `docs/reports/stage-N-baseline.md` 再宣布阶段完成。
4. **Dependabot：** 已禁用，勿重新打开批量自动 PR。
5. **语义：** 保留自研 ReAct；Worker 禁止再委派；at-least-once；Redis fail-closed；UNKNOWN 禁止盲目重试；副作用不确定时人工对账。
6. **语言：** 对用户用简体中文。

---

## 阶段 8 启动清单

在新窗口对 Agent 说：

> 读 `docs/handoff/CONTINUE-STAGE-8.md` 和计划中的阶段 8，确认阶段 7 已合入 main 且已有 stage-7-baseline 后，使用 executing-plans + git worktree，从最新 main 创建 `feat/stage-8-validation`，执行阶段 8 第一批任务。

**建议第一批（默认）：**

1. 补齐关键契约/集成测试缺口（gRPC/SSE、Testcontainers 优先项）
2. 整理故障演练清单与可自动化子集（Engine 宕机、Redis 中断）
3. 压测脚手架（从 50 并发阶梯起步；未跑满勿写简历数字）

**验收锚点（计划原文，整阶段）：**

- 压测错误率低于 1%，且无持续资源泄漏（须实测）
- 单 Engine 故障不影响新请求（须演练证据）
- 发布、回滚和数据库恢复有可复现记录

---

## 常用命令

```powershell
git checkout main
git pull --ff-only origin main

git worktree add .worktrees/phase-8-validation -b feat/stage-8-validation

cd agent-engine; gofmt -l .; go vet ./...; go test ./...
cd ..\agent-ingest; gofmt -l .; go vet ./...; go test ./...
cd ..\agent-admin; mvn --batch-mode --no-transfer-progress verify
docker compose -f deploy\docker-compose.yml config --quiet
```

---

## 新窗口首条提示词（可复制）

```text
请先阅读 docs/handoff/CONTINUE-STAGE-8.md 与 docs/plans/2026-07-15-agent-platform-bat-roadmap.md 的阶段 8。
确认阶段 7 已合入 main 且已有 stage-7-baseline 后，使用 executing-plans + git worktree，从最新 main 创建 feat/stage-8-validation，执行阶段 8 第一批任务，完成后停在审查点。
遵守：保留自研 ReAct；Worker 禁止再委派；at-least-once；Redis fail-closed；UNKNOWN 禁止盲目重试；不把延期项写成已完成；不宣称未实测的 30s RTO / 500 并发 / 检索 p95 / 生产 Recall@5。
```

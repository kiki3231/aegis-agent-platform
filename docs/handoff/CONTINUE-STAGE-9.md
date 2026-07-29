# 会话交接：进入阶段 9（面试材料与收尾）

> 新窗口请先读本文件，再读计划与阶段报告。不要把延期项写成已完成。

**保存日期：** 2026-07-29  
**仓库：** https://github.com/kiki3231/aegis-agent-platform（私有）  
**本地路径：** `E:\工作相关\项目\project1-agent`  
**阶段 8：** PR [#21](https://github.com/kiki3231/aegis-agent-platform/pull/21)–[#25](https://github.com/kiki3231/aegis-agent-platform/pull/25) 均已合入；见 `docs/reports/stage-8-baseline.md`（以 `origin/main` 为准，当前约 `3088e7e`）

---

## 一句话状态

阶段 **0–8 均已合入 `main` 且各有 baseline**。  
下一步是 **阶段 9：面试材料与收尾**（架构/时序/故障图、四份 ADR、报告归档、5/15 分钟演示、简历与追问——**严格只用实测数字**）。

---

## 必读文档（按顺序）

1. `docs/handoff/CONTINUE-STAGE-9.md`（本文件）
2. `docs/plans/2026-07-15-agent-platform-bat-roadmap.md`（执行检查点 + 阶段 9 任务/验收）
3. `docs/reports/stage-8-baseline.md`（及 `stage-8-batch-*-notes.md`）
4. `docs/reports/stage-7-baseline.md` … `stage-0-baseline.md`（按需）
5. `docs/drills/fault-drill-checklist.md`、`docs/loadtest/results-20260728.md`
6. `docs/demos/stage-7-supervisor.md`、`docs/reports/stage-6-rag-eval-fixture.md`
7. `CONTRIBUTING.md`

---

## 已完成（有证据，可写进简历——须带环境限定）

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
| 8 | 契约/SSE/Testcontainers；Compose+Envoy D2；Mock 50–500 压测 error_rate=0；~5min 资源观测；PG 备份恢复；Kind 滚动/回滚；`stage-8-baseline.md` |

### 阶段 8 证据索引（写简历前核对）

| 主张 | 证据路径 |
| --- | --- |
| 单 Engine 宕机后新请求仍通 | `docs/drills/records/engine-failover-20260728-231852.md` |
| Mock 压测 50–500 错误率 0 | `docs/loadtest/results-20260728.md`（500 档 p50≈2.1s） |
| ~5min 未触发持续增长启发式 | `docs/drills/records/resource-leak-observe-20260729-214753.md` |
| Kind 发布/回滚 | `docs/drills/records/k8s-rollout-20260729-221050.md` |
| PG 逻辑备份恢复 | `docs/drills/records/postgres-backup-restore-20260727-220906.md` |

---

## 明确未完成 / 禁止宣称

- **未实测** kill-owner 后 **30s RTO** 端到端计时
- **未实测** 检索 **p95**；**未宣称** 生产 **Recall@5≥0.80**（离线夹具 ≈0.72 / Mock）
- **500 并发**仅为 Mock/Compose **短跑**（须写环境与延迟）；非生产容量结论
- 资源「无泄漏」仅为 **约 5 分钟窗口**，非多小时 soak
- K8s 证据为 **本地 Kind**，非托管云生产 SLA
- PDF/Word 解析；Admin→Kafka 生产端；Compose 未挂 ingest
- Compose 默认明文 gRPC；无 Envoy TLS 终结 / 生产 CA 轮换
- 限流 user 维暂用 session_id
- 不承诺 exactly-once；真实模型 E2E 非强制已完成项

---

## 阶段 8 四批 PR（归档）

| 批 | PR | 要点 |
| --- | --- | --- |
| 1 | [#21](https://github.com/kiki3231/aegis-agent-platform/pull/21) | 契约测、故障清单、压测脚手架 |
| 2 | [#22](https://github.com/kiki3231/aegis-agent-platform/pull/22) | K8s 清单、PG runbook/演练、本机双进程 D2 |
| 3 | [#23](https://github.com/kiki3231/aegis-agent-platform/pull/23) | Compose+Envoy D2、阶梯压测实测 |
| 4 | [#24](https://github.com/kiki3231/aegis-agent-platform/pull/24) | 资源观测；当时 K8s BLOCKED |
| 补 | [#25](https://github.com/kiki3231/aegis-agent-platform/pull/25) | Kind 滚动 PASS + `stage-8-baseline.md` |

工作树习惯路径：`.worktrees/phase-8-validation`（后续阶段 9 请新建，例如 `.worktrees/phase-9-interview`）。

---

## 协作约定（新窗口必须遵守）

1. **技能：** `executing-plans`；开干前 `using-git-worktrees`；每批验收后停等人审。
2. **分支：** 不直接在 `main` 开发。示例：`feat/stage-9-interview`，worktree：`.worktrees/phase-9-interview`。
3. **流程：** 功能分支 → PR → CI → squash 合并 → 删分支；写 `docs/reports/stage-9-baseline.md` 再宣布阶段 9 完成。
4. **Dependabot：** 已禁用，勿重新打开批量自动 PR。
5. **语义：** 保留自研 ReAct；Worker 禁止再委派；at-least-once；Redis fail-closed；UNKNOWN 禁止盲目重试；副作用不确定时人工对账。
6. **简历铁律：** 只写当次实测；区分「已验证成果」与「设计目标」；禁止把延期项写成已完成。
7. **语言：** 对用户用简体中文。

---

## 阶段 9 启动清单

在新窗口对 Agent 说（或复制文末提示词）：

> 读 `CONTINUE-STAGE-9.md` 和计划中的阶段 9，确认阶段 8 已合入且已有 `stage-8-baseline.md` 后，使用 executing-plans + git worktree，从最新 main 创建 `feat/stage-9-interview`，执行阶段 9 第一批。

**建议第一批（默认）：**

1. 架构图 + 关键时序图（Chat/lease/恢复/委派择要）+ 故障模型（对照演练清单）
2. 四份 ADR 骨架或首批两份：自研 ReAct；at-least-once / PG 事件存储（或 Go+Java 边界）
3. 从已有 baseline/演练/压测/RAG 评估 **归档索引**（不要重写未测数字）

**验收锚点（计划原文，整阶段）：**

- 干净环境可复现实验和演示
- 每项简历成果都有代码、测试、指标或报告作为证据

---

## 常用命令

```powershell
git checkout main
git pull --ff-only origin main

git worktree add .worktrees/phase-9-interview -b feat/stage-9-interview

cd agent-engine; gofmt -l .; go vet ./...; go test ./...
cd ..\agent-ingest; gofmt -l .; go vet ./...; go test ./...
cd ..\agent-admin; mvn --batch-mode --no-transfer-progress verify
docker compose -f deploy\docker-compose.yml config --quiet
kubectl kustomize deploy\k8s
```

---

## 新窗口首条提示词（可复制）

```text
请先阅读：
1. docs/handoff/CONTINUE-STAGE-9.md
2. docs/plans/2026-07-15-agent-platform-bat-roadmap.md 的阶段 9
3. docs/reports/stage-8-baseline.md

当前事实（以 origin/main 为准）：
- 阶段 0–8 已完成；阶段 8 = PR #21–#25（含 stage-8-baseline.md）
- 下一步是阶段 9：面试材料与收尾；尚未开始，无 stage-9-baseline.md

请使用 executing-plans + using-git-worktrees：
- 先 git fetch / pull 最新 main
- 在隔离 worktree 创建 feat/stage-9-interview（如 .worktrees/phase-9-interview）
- 执行阶段 9 第一批（建议：架构/时序/故障图 + ADR 起步 + 证据归档索引），完成后停在审查点

遵守：
- 保留自研 ReAct；Worker 禁止再委派；at-least-once；Redis fail-closed；UNKNOWN 禁止盲目重试
- 不把延期项写成已完成
- 简历/演示只写当次实测；禁止宣称未实测的 30s RTO、生产 Recall@5、检索 p95、多小时无泄漏、托管云 SLA、exactly-once
- 500 并发若提及必须写明 Mock/Compose 短跑及延迟

对用户用简体中文；每批结束停审查点。
```

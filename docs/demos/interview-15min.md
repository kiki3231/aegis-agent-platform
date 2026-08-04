# 面试演示：15 分钟流程

**目标：** 在 5 分钟骨架上展开委派、恢复语义、RAG 边界与运维证据。  
**铁律：** 与 [`evidence-index.md`](../interview/evidence-index.md) 一致；数字必须带来源环境。

短版：[`interview-5min.md`](./interview-5min.md)  
Supervisor 种子：[`stage-7-supervisor.md`](./stage-7-supervisor.md)

---

## 时间盒（约 15 分钟）

| 分钟 | 板块 | 动作 / 证据 |
| ---: | --- | --- |
| 0–2 | 定位 + 架构 | `docs/architecture/overview.md`；ADR 0001/0003 各一句 |
| 2–5 | Chat + 语义 | 一条 SSE Chat；讲 `request_id`、`event_seq`、at-least-once（ADR 0002/0004） |
| 5–8 | 可靠性 | D1 fail-closed（测）或 D2 failover 记录；**禁止 30s RTO**；可选提 SSE 续传 |
| 8–11 | 多 Agent 或 RAG 二选一加深 | **A.** Supervisor 种子提问（真实 LLM）或单测故事（Mock）；**B.** RAG 夹具 Recall@5=0.72 / Mock，明确非生产 |
| 11–13 | 运维证据快翻 | 压测表；或 Kind 滚动；或 PG 备份恢复——各 20–30 秒 |
| 13–15 | 边界 + 提问 | 朗读「未完成」3 条；邀请追问 |

---

## 板块话术要点

### 1. 架构（控制面 / 执行面）

- Java：JWT、Agent 发布、SSE、Outbox→etcd  
- Go：ReAct 步骤机、lease、checkpoint、工具/MCP/RAG、`delegate_to_*`  
- 默认 Compose gRPC **明文**；可选 TLS ≠ 生产 mTLS  

### 2. Chat 与 at-least-once

- 同 `request_id` 不双建 run  
- 事件可重放；客户端按 `event_seq` 去重  
- 检查点恢复允许重做安全点  
- 副作用 UNKNOWN → **禁止自动重试**  

### 3. 故障与演练

| 可讲 | 证据 |
| --- | --- |
| Redis 不可用拒绝 Chat | 契约测 D1 |
| 停一台 Engine，LB 新请求仍通 | `engine-failover-20260728-231852.md` |
| PG 逻辑备份恢复 | `postgres-backup-restore-20260727-220906.md` |
| Kind 滚动 / undo | `k8s-rollout-20260729-221050.md`（本地 Kind） |

### 4A. Supervisor（若选）

```powershell
psql -h localhost -p 5433 -U agent -d agent_platform -f data/seed-stage7-supervisor.sql
```

对 `agentId=12` 提问（见 stage-7 文档）。强调：

- 单层委派；Worker **没有** `delegate_to_*`  
- Mock 下可用单测证明注入与失败 observation，不硬拗完整自然语言 E2E  

### 4B. RAG（若选）

```powershell
Set-Location agent-engine
go run ./cmd/rag-eval testdata/rag_eval
```

口播：**Mock Embedding**，夹具 Recall@5≈**0.72**，目标 0.80 **未达标**；**未测**检索 p95；PDF/Word、Compose ingest 未做。

### 5. 压测一句模板（务必完整）

> 在 Compose 双 Engine + Envoy、Mock LLM、限流关闭的短跑里，50/100/200/500 并发错误率都是 0；500 档 p50 大约 2.1 秒。这是实验室短跑，不是生产容量。

---

## 现场备选命令（按需，勿全跑）

```powershell
# Failover（需双 Engine + Envoy）
.\scripts\drills\engine-failover.ps1

# 压测（环境同 results-20260728）
# 见 docs/loadtest/README.md

# Kind 滚动（有集群时）
.\scripts\drills\k8s-rollout.ps1 -Apply
```

面试中更稳妥：**预开记录文件**，口播数字，而不是现场压 500。

---

## 收尾「诚实清单」（建议读出）

1. 未实测 kill-owner **30s RTO**  
2. 未宣称生产 **Recall@5≥0.80** / 检索 **p95**  
3. 资源「无泄漏」仅有 **约 5 分钟**窗口  
4. K8s 证据是 **Kind**，不是托管云 SLA  
5. **不承诺** exactly-once  

---

## 与 ADR / 图示索引

| 材料 | 路径 |
| --- | --- |
| 时序 | `docs/architecture/sequences.md` |
| 故障模型 | `docs/architecture/fault-model.md` |
| 简历条目 | `docs/interview/resume-bullets.md` |
| 四份 ADR | `docs/adr/README.md` |

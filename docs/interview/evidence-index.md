# 面试证据归档索引

**用途：** 简历 / 演示 / 追问时，把「主张」映射到「证据路径」。  
**规则：** 只引用当次实测；区分已验证成果与设计目标；不把延期项写成已完成。  
**基线提交：** 阶段 9 第一批已合入（PR #27）；本索引随材料迭代。

---

## 一、已验证成果（可写，须带环境限定）

| 主张（克制表述） | 环境限定 | 证据 |
| --- | --- | --- |
| 双 Engine + Envoy 下停一台后，LB 上新 Chat 仍通 | Compose；脚本墙钟；**非** 30s RTO | `docs/drills/records/engine-failover-20260728-231852.md` |
| Mock 压测 50/100/200/500 错误率 0 | Compose+Envoy；Mock LLM；限流关闭；**短跑**；500 档 p50≈2.1s / p95≈2.1s | `docs/loadtest/results-20260728.md` |
| ~5 分钟资源观测未触发持续增长启发式 | Compose；concurrency=50；**非**多小时 soak | `docs/drills/records/resource-leak-observe-20260729-214753.md` |
| Kind 上 Deployment 滚动升级 + `rollout undo` | 本地 Kind `aegis-stage8`；**非**托管云 SLA | `docs/drills/records/k8s-rollout-20260729-221050.md` |
| PostgreSQL 逻辑备份恢复探针一致 | 本机脚本；pg_dump/restore | `docs/drills/records/postgres-backup-restore-20260727-220906.md` |
| Redis 不可用时 Chat fail-closed | 契约 / 单测 | `TestChatContractRedisFailClosed`；`TestRedisUnavailableFailClosed`；清单 D1 |
| 工具 UNKNOWN 禁止自动重试 | 单测 | `internal/toolinv`；`docs/reports/stage-3-baseline.md` |
| `request_id` 幂等建 run；`event_seq` + SSE 续传 | 单测 / 阶段 1–2 baseline | `docs/reports/stage-1-baseline.md`；`stage-2-baseline.md` |
| 官方 MCP SDK + stdio/HTTP + 动态目录 | 阶段 5 baseline | `docs/reports/stage-5-baseline.md` |
| RAG 入库/检索 MVP + 离线夹具跑分 | Mock Embedding；夹具 Recall@5=**0.72**（≠生产达标） | `docs/reports/stage-6-baseline.md`；`stage-6-rag-eval-fixture.md` |
| Supervisor 单层委派；Worker 禁再委派 | 单测 + 演示种子 | `docs/reports/stage-7-baseline.md`；`docs/demos/stage-7-supervisor.md` |

### 压测数字速查（唯一权威短跑表）

摘自 `docs/loadtest/results-20260728.md`（Mock / Compose+Envoy）：

| 并发 | 错误率 | p50 (ms) | p95 (ms) |
| ---: | ---: | ---: | ---: |
| 50 | 0 | 796.7 | 815.2 |
| 100 | 0 | 799.4 | 815.7 |
| 200 | 0 | 819.6 | 889.6 |
| 500 | 0 | 2074.8 | 2090.6 |

---

## 二、设计目标 / 未完成（禁止写成已完成）

| 话题 | 现状 | 勿写 |
| --- | --- | --- |
| kill-owner **30s RTO** | 未做端到端计时 | 「已验证 30s 恢复」 |
| 检索 **p95** | 未测 | 「p95&lt;300ms」 |
| 生产 **Recall@5≥0.80** | 离线夹具 ≈0.72 / Mock | 「生产召回已达标」 |
| 500 并发容量结论 | 仅 Mock 短跑 | 脱离环境写「支撑 500 生产并发」 |
| 资源无泄漏 | 仅 ~5min 窗口 | 「多小时 soak 无泄漏」 |
| K8s 生产 SLA | 仅 Kind | 托管云 RTO/RPO |
| exactly-once | 明确不承诺 | 任何 exactly-once 成果表述 |
| PDF/Word；Admin→Kafka；Compose 挂 ingest | 未做 | 「已支持文档解析全链路」 |
| Compose 默认 gRPC TLS / Envoy TLS 终结 | 未做 | 「生产级 mTLS 已落地」 |

---

## 三、阶段 baseline 目录

| 阶段 | 文件 |
| --- | ---: |
| 0–8 | `docs/reports/stage-0-baseline.md` … `stage-8-baseline.md` |
| 8 分批笔记 | `docs/reports/stage-8-batch-*-notes.md` |
| 阶段 8 总览 | `docs/reports/stage-8-baseline.md` |
| 阶段 9 | **尚未**写 `stage-9-baseline.md`（整阶段完成后再写） |

---

## 四、演练 / 压测 / RAG / 演示入口

| 类型 | 入口 |
| --- | --- |
| 故障清单 | `docs/drills/fault-drill-checklist.md` |
| 演练记录 | `docs/drills/records/` |
| 压测说明 | `docs/loadtest/README.md` |
| PG 备份 runbook | `docs/runbooks/postgres-backup-restore.md` |
| Supervisor 演示 | `docs/demos/stage-7-supervisor.md` |
| 5 / 15 分钟面试演示 | `docs/demos/interview-5min.md`；`docs/demos/interview-15min.md` |
| 简历条目 | `docs/interview/resume-bullets.md` |
| 架构图 | `docs/architecture/` |
| ADR | `docs/adr/` |

---

## 五、图示与 ADR 交叉引用

- 架构 / 时序 / 故障：`docs/architecture/README.md`
- 自研 ReAct：`docs/adr/0001-self-hosted-react.md`
- at-least-once：`docs/adr/0002-at-least-once.md`
- Go+Java 边界：`docs/adr/0003-go-java-boundary.md`（Accepted）
- PG 事件事实源：`docs/adr/0004-postgres-event-store.md`（Accepted）

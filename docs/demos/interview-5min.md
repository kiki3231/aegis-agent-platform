# 面试演示：5 分钟流程

**目标：** 用最短路径讲清「这是执行控制面，不是套壳 Chat」。  
**环境：** 本机 Compose + Admin +（至少）一路 Engine；可用 Mock LLM。  
**铁律：** 只说当次能指到的证据；禁止 30s RTO / 生产 Recall@5 / 检索 p95 / 多小时无泄漏 / 托管云 SLA / exactly-once。

证据总表：[`docs/interview/evidence-index.md`](../interview/evidence-index.md)

---

## 时间盒（约 5 分钟）

| 分钟 | 做什么 | 说什么（克制） |
| ---: | --- | --- |
| 0:00–0:40 | 一句话定位 + 打开架构图 | Go 执行面 + Java 控制面；自研 ReAct；at-least-once；Redis fail-closed |
| 0:40–2:00 | 调试页或 curl 发一条 Chat | 展示 SSE 事件流；点出 `request_id` / `event_seq`（或日志/库里的 run） |
| 2:00–3:20 | 指故障模型 D1 或 D2 | **优先口播有证据的：** Redis 不可用拒绝执行；或 Compose 停一台 Engine 后 LB 新请求仍通（**不说 30s RTO**） |
| 3:20–4:20 | 指压测表一行 | Mock/Compose 短跑：50–500 错误率 0；若提 500，必须带 p50≈2.1s |
| 4:20–5:00 | 收尾边界 | Worker 单层委派；UNKNOWN 禁盲重试；列出「没做/没测」各 1 条 |

---

## 推荐口播稿（可压缩）

> 这是一个 Agent **执行控制面**：Java 做鉴权、配置和 SSE；Go 跑自研 ReAct，用 Redis lease+fencing 做跨实例互斥，PostgreSQL 存 run 事件和检查点，语义是 **at-least-once**，不承诺 exactly-once。  
> 现场看一条 Chat 的流式事件。可靠性上：Redis 挂了我们 **fail-closed**，不会无锁跑；双 Engine + Envoy 下我停过一台，LB 上新请求仍通——有演练记录，但 **没有**做 kill-owner 的 30 秒 RTO 计时。  
> 压测是 Mock + Compose 短跑，最高测到 500 并发错误率 0，500 档延迟大概两秒级，不是生产容量结论。

---

## 最小操作清单

```powershell
# 1) 基础设施（若未起）
docker compose -f deploy/docker-compose.yml up -d
# 需要 failover 口播时：确保 engine-a/b + envoy 在跑

# 2) Admin + Engine（本机或 Compose）
# 见 README；未配 LLM Key 时走 Mock

# 3) 打开调试页
# http://localhost:8080/debug.html
```

可选（面试前预热，不必现场敲）：

- 翻开 `docs/drills/records/engine-failover-20260728-231852.md`
- 翻开 `docs/loadtest/results-20260728.md` 表格

---

## 不要现场承诺的句式

| 错误 | 替换 |
| --- | --- |
| 「我们 30 秒内自动恢复」 | 「有双实例 failover 记录；RTO 秒级目标未做端到端计时」 |
| 「召回做到 0.8」 | 「离线夹具 Mock Embedding Recall@5≈0.72，未宣称生产达标」 |
| 「exactly-once」 | 「at-least-once + 幂等 / 去重」 |
| 「生产无泄漏」 | 「约 5 分钟观测窗口未触发持续增长启发式」 |

更长路径（Supervisor / RAG / Kind / 备份）见 [interview-15min.md](./interview-15min.md)。

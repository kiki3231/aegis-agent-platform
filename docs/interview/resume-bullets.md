# 简历项目描述（严格对齐实测）

**用法：** 复制前按目标岗位删减；每条成果须能指回 [`evidence-index.md`](./evidence-index.md)。  
**更新规则：** 只有新证据合入后才改数字；禁止把设计目标写成成果。

---

## 项目一句话

面向高可靠 Agent 执行的控制面：Java 配置/鉴权/SSE + Go 自研 ReAct 执行引擎，PostgreSQL 事件与检查点，Redis lease（fail-closed），支持 MCP/RAG/单层多 Agent；以 at-least-once 为语义，不承诺 exactly-once。

---

## 可写成果（带环境）

以下条目已压缩为简历风格；括号内为环境限定，投递时可改成脚注或面试口述。

1. **跨实例执行互斥与恢复语义：** 实现 Redis owner lease + fencing；Redis 不可用时拒绝 Chat（fail-closed）；运行事件与安全检查点落 PostgreSQL，支持 SSE `Last-Event-ID` 续传与检查点恢复（at-least-once）。  
2. **双实例故障切换（实验室）：** Docker Compose 双 Engine + Envoy 下停止单实例后，经负载均衡的新 Chat 探测仍成功（有演练记录；**未做** kill-owner 30s RTO 端到端计时）。  
3. **工具可靠性：** 工具调用审计状态机；副作用超时/不确定 → UNKNOWN 并禁止盲目重试；幂等键去重骨架（单测覆盖）。  
4. **安全与观测：** JWT/RBAC；可选内部 gRPC TLS（Compose 默认明文）；LLM 熔断、限流；OTel→Tempo / Prometheus / Grafana 本机闭环。  
5. **MCP：** 官方 Go MCP SDK，stdio 与 Streamable HTTP，动态目录接入与 Supervise 熔断。  
6. **RAG MVP：** Markdown 切片、Embedding、pgvector 检索（RRF+引用）；100 条离线夹具在 Mock Embedding 下 Recall@5≈**0.72**（**低于** 0.80 目标，非生产达标）；**未测**检索 p95。  
7. **Supervisor-Worker：** `delegate_to_*` 单层委派，Worker 禁止再委派；预算/超时/并发骨架与结构化失败 observation。  
8. **验证与发布演练：** Mock/Compose 短跑压测 50–500 并发错误率 0（500 档 p50≈2.1s）；约 5 分钟资源观测未触发持续增长启发式；本机 PostgreSQL 逻辑备份恢复；本地 Kind 完成滚动升级与回滚（**非**托管云 SLA）。

### 压测数字（若简历篇幅允许写一行）

> 本机 Compose + Envoy + Mock LLM 短跑：并发 50/100/200/500 错误率均为 0；500 并发时 p50≈2075ms / p95≈2091ms（详见 `docs/loadtest/results-20260728.md`）。

---

## 项目技术栈（可放技能栏）

Go、Java/Spring Boot、gRPC、SSE、PostgreSQL/pgvector、Redis、etcd、Kafka（入库路径）、MCP、OpenTelemetry、Prometheus/Grafana、Docker Compose、Kubernetes（Kind）

---

## 禁止写入简历的表述

| 勿写 | 原因 |
| --- | --- |
| 已验证 30s RTO / 故障 30 秒恢复 | 未做端到端计时 |
| 生产 Recall@5≥0.80 | 仅有夹具 0.72 / Mock |
| 检索 p95&lt;300ms | 未测 |
| 支撑生产 500 并发 | 仅 Mock 短跑 |
| 长时间无内存泄漏 | 仅 ~5min 窗口 |
| 云上高可用 SLA / 多 AZ | 仅 Kind / Compose |
| exactly-once 消息或工具语义 | 明确不承诺 |
| 生产级 mTLS / Envoy TLS 终结 | 未做 |
| PDF/Word 解析已完成 | 未做 |

---

## 成果 vs 设计目标（面试可用对照）

| 设计目标 | 当前成果表述 |
| --- | --- |
| 跨实例 30s 内恢复 | 有双实例新请求仍通的演练；RTO 未计时 |
| Recall@5≥0.80 | 夹具 0.72（Mock），目标未达标 |
| 事件 RPO=0（生产） | PG 为已提交事件事实源；无托管云 RPO 计量 |
| exactly-once | 坚持 at-least-once + 幂等/对账 |

---

## 与演示材料

- 5 分钟：`docs/demos/interview-5min.md`  
- 15 分钟：`docs/demos/interview-15min.md`  
- 高频追问：阶段 9 后续批补齐（本文件不展开长答）

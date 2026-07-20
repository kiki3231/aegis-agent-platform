# Aegis Agent Platform 实施计划

> 执行要求：使用 `executing-plans` skill，按阶段执行；每完成一个阶段必须完成验证、提交、推送、更新本文件的进度记录，然后停止并等待审查。

**目标：** 在现有单 Agent MVP 基础上，建设一个可运行、可恢复、可观测、可压测的高可靠 Agent 执行控制面，形成可信的 BAT 后端 / Agent 平台面试项目。

**架构方案：** 保留并工程化现有自研 ReAct 执行器。Java 作为控制面，Go 作为执行面；PostgreSQL 保存配置、运行事件和检查点，Redis 提供租约、去重和限流，etcd 提供工具目录，Kafka 承载 RAG 入库异步任务。

**技术栈：** Go 1.25、Java 17、Spring Boot 3.3、gRPC、PostgreSQL 16 + pgvector、Redis 7、etcd 3.5、Kafka、OpenTelemetry、Prometheus、Docker Compose、Kubernetes。

---

## 执行检查点

- 当前阶段：阶段 4——安全、过载保护与可观测性（进行中）
- 当前状态：阶段 4 **第一批 + 第二批**已提交到 `feat/stage-4-security-observability`（待推送/PR；**未宣称整阶段完成**）
- 已完成阶段：阶段 0（PR #1）；阶段 1（PR #10）；阶段 2（PR #13）；阶段 3（PR #14 squash 合入 main）
- 阶段 4 第一批交付：JWT+RBAC（ADMIN/DEVELOPER/VIEWER）；gRPC TLS 可选 + `deploy/certs` 可测证书方案；Secret 仅存 `env:` 引用；LLM 429/5xx 退避与熔断骨架
- 阶段 4 第二批交付：
  - 四级限流（global/user/agent/model；Redis 固定窗口；不可用 fail-closed；user 维暂用 session_id）
  - 有界事件队列（`drop_tokens` / `fail_fast`）+ Admin 有界 Chat 线程池（禁无限 `new Thread`）
  - OTel span 骨架（`agent.run` / `llm.call` / `tool.call` / `rag.search` 占位；默认 noop，无 Collector 闭环）
  - Prometheus 业务计数器 + `deploy/grafana/aegis-agent-engine.json` 手动导入骨架
- 阶段 4 仍未做 / 不宣称：OTel Collector→Tempo 闭环；Grafana「一次调用定位」端到端；Envoy TLS 终结；生产 CA/轮换；`stage-4-baseline.md`；30s RTO / 500 并发实测
- 阶段 2/3 缺口（仍未宣称）：kill owner 30s RTO 端到端计时未做；无 500 并发实测
- 下一步：推送分支并开 PR，或补强观测闭环后再合并
- 交接：`docs/handoff/CONTINUE-STAGE-4.md`
- 最后更新：2026-07-21（阶段 4 第一批+第二批已提交）

## 事实基线

当前仓库约完成目标的 45%–50%：

- 已完成：自研 ReAct（显式步骤）、工具并发、循环检测、上下文压缩、gRPC Streaming、Java SSE、Agent CRUD、etcd HTTP 工具注册、run 持久化、lease/fencing、checkpoint、SSE 续传、双 Engine Compose、工具审计状态机、幂等骨架、Outbox、etcd watch 加固、HTTP SSRF 基线。
- 部分完成：危险操作确认、Prometheus；JWT/限流/OTel 仍弱。
- 尚未完成：MCP、RAG、多 Agent Supervisor、OTel 闭环、压测、完整故障演练计时、JWT 鉴权。

关键约束：

- 保留自研 ReAct，不迁移 Eino，不虚报 LangChain4j。
- MCP 使用官方 Go SDK；stdio 用于本地进程，Streamable HTTP 用于远程服务。
- 请求和事件采用 at-least-once 语义，通过幂等键和事件序号去重。
- 不承诺无法控制的 exactly-once；副作用结果不确定时进入人工对账。
- “500 并发”是压测目标，简历只写最终实测数据。

## 目标架构

```mermaid
flowchart LR
    Client[Web或开放API] --> Admin[Java控制面]
    Admin --> PG[(PostgreSQL)]
    Admin --> Outbox[事务Outbox]
    Outbox --> Etcd[(etcd工具目录)]

    Admin -->|"gRPC负载均衡"| EngineA[GoEngineA]
    Admin -->|"gRPC负载均衡"| EngineB[GoEngineB]

    EngineA --> Redis[(Redis租约与去重)]
    EngineB --> Redis
    EngineA --> PG
    EngineB --> PG

    EngineA --> LLM[LLMProvider]
    EngineA --> MCP[MCPServers]
    EngineA --> RAG[RAG检索工具]

    Kafka[(Kafka)] --> Ingest[RAG入库Worker]
    Ingest --> PG

    Admin --> Telemetry[OTel与Prometheus]
    EngineA --> Telemetry
    EngineB --> Telemetry
```

## 阶段 0：可信工程基线

**目标周期：** 1–3 天

**任务：**

1. 建立 Git 仓库、私有远程仓库、分支与提交规范。
2. 清理构建产物跟踪风险，补充 `.gitignore`。
3. 验证 `go test ./...`、`mvn test` 和 Docker Compose 配置。
4. 固定 Go、Java、Maven、Docker 版本并记录环境要求。
5. 建立 GitHub Actions，覆盖 Go 测试、Java 测试与构建。
6. 修订 README，严格区分“已实现、开发中、规划中”。
7. 形成阶段 0 基线验证记录。

**验收：**

- 干净环境可根据 README 启动。
- Go、Java 构建测试结果有可复现记录。
- CI 配置可在 GitHub 执行。
- 仓库不包含构建产物或敏感信息。

## 阶段 1：执行协议与持久化状态机

**目标周期：** 第 1 周

**任务：**

1. 在 `proto/agent.proto` 增加 `request_id`、`run_id`、`event_seq`、`resume_from_seq`。
2. 定义 PENDING、RUNNING、WAITING_CONFIRM、SUCCEEDED、FAILED、CANCELLED、RECOVERING 状态。
3. 增加 `agent_runs`、`run_events`、`run_checkpoints`、`tool_invocations`、`outbox_events`。
4. 将 ReAct 循环重构为显式状态机，保留循环检测、上下文压缩和级联取消。
5. Agent 发布时冻结定义、Worker、工具和知识库版本快照。

**验收：**

- 相同 `request_id` 只创建一个 run。
- 每次状态转换均有持久化记录和自动化测试。
- Proto 兼容性和数据库迁移测试通过。

## 阶段 2：跨实例恢复与流式续传

**目标周期：** 第 2 周

**任务：**

1. 实现 Redis owner lease 与 fencing token。
2. 在 LLM 和工具执行前后保存安全检查点。
3. 持久化运行事件并支持 `Last-Event-ID` 续传。
4. 拆分 Java `ChatBridgeService` 的命令、gRPC 和 SSE 职责。
5. 增加优雅停机、readiness、恢复扫描和双 Engine 负载均衡。

**验收：**

- Kill 当前 Engine 后，另一实例在 30 秒内从安全点恢复。
- SSE 重连后事件无缺口，重复事件可通过序号去重。
- Redis 不可用时 fail-closed，不允许无锁执行。

## 阶段 3：工具可靠性与控制面一致性

**目标周期：** 第 3 周

**任务：**

1. 将工具审计写入 PostgreSQL。
2. 建立 PREPARED、RUNNING、SUCCEEDED、FAILED、UNKNOWN 工具调用状态。
3. 实现幂等键模板、Redis/PG 去重及 HTTP `Idempotency-Key` 透传。
4. UNKNOWN 结果禁止自动重试，进入人工对账。
5. 使用事务 Outbox 同步 PostgreSQL 与 etcd。
6. etcd watch 支持 revision、断线重连、compaction 后全量同步。
7. 为远程 HTTP 工具增加 SSRF、DNS rebinding、响应大小和 Schema 限制。

**验收：**

- 重放相同幂等工具调用 1000 次，实际副作用一次。
- DB 成功、etcd 失败后能够最终一致。
- etcd compact 后工具目录自动恢复。

## 阶段 4：安全、过载保护与可观测性

**目标周期：** 第 4 周

**任务：**

1. 增加 JWT 和 ADMIN、DEVELOPER、VIEWER 角色。
2. 启用内部 gRPC TLS，Secret 仅保存引用。
3. 为 LLM 实现 429/5xx 退避、熔断和并发隔离。
4. 增加全局、用户、Agent、模型四级限流。
5. 使用有界事件队列并定义慢消费者策略。
6. 接入 OTel agent、llm、tool、rag span。
7. 增加 Prometheus 业务指标和 Grafana 仪表盘。

**验收：**

- 日志和 trace 不包含 API Key、Token 或敏感工具参数。
- LLM 故障不会触发重试风暴。
- 过载时快速拒绝，不持续创建 goroutine 或线程。

## 阶段 5：MCP 接入

**目标周期：** 第 5 周

**任务：**

1. 使用官方 MCP Go SDK。
2. 实现 stdio 与 Streamable HTTP transport。
3. 完成协议协商、工具发现、调用、超时和健康检查。
4. 实现 stdio 进程拉起、重启、熔断和清理。
5. 工具名称统一为 `mcp__server__tool`。
6. 增加 demo MCP Server 和协议契约测试。

**验收：**

- 动态接入 MCP Server 无需重启 Engine。
- 断线、崩溃、超时和协议不兼容均有确定结果。

## 阶段 6：RAG 混合检索 MVP

**目标周期：** 第 6–7 周

**任务：**

1. 新建 `agent-ingest`，消费 Kafka `doc.ingest`。
2. 使用 Outbox/Inbox 防止重复入库。
3. 实现 Markdown、PDF、Word 基础解析和标题感知切片。
4. 调用 Embedding 并写入 pgvector。
5. 实现向量检索、全文检索、RRF 融合和来源引用。
6. 建立约 100 条固定评估集。

**验收：**

- 重复 Kafka 消息不重复生成 chunk。
- 10 万 chunk 下检索 p95 小于 300ms。
- Recall@5 目标不低于 0.80；不足时再评估 reranker。

## 阶段 7：Supervisor-Worker

**目标周期：** 第 8 周

**任务：**

1. Worker 作为 `delegate_to_xxx` 工具暴露。
2. Worker 使用独立上下文，只允许一层委派。
3. 限制总 token、总超时和最大并发 Worker。
4. Worker 失败作为结构化 observation 返回。
5. Agent 版本快照冻结 Worker 版本。
6. 准备运维助手与竞品调研助手演示场景。

**验收：**

- Worker 无法再次委派。
- 并发 Worker 不突破预算。
- Worker 超时不造成资源泄漏。

## 阶段 8：系统验证与部署

**目标周期：** 第 9 周

**任务：**

1. 补齐 Go、JUnit、Testcontainers、gRPC/SSE 契约和真实模型 E2E。
2. 演练断网、Engine 宕机、Redis 中断、etcd compaction、LLM 429。
3. 执行 50、100、200、500 并发阶梯压测。
4. 增加 Kubernetes Deployment、Service、PDB、readiness 和滚动升级。
5. 完成 PostgreSQL 备份恢复演练和 runbook。

**验收：**

- 压测错误率低于 1%，且无持续资源泄漏。
- 单 Engine 故障不影响新请求。
- 发布、回滚和数据库恢复有可复现记录。

## 阶段 9：面试材料与收尾

**目标周期：** 第 10 周

**任务：**

1. 输出架构图、时序图和故障模型。
2. 编写自研 ReAct、Go+Java、PG 事件存储、at-least-once 四份 ADR。
3. 归档压测、故障演练和 RAG 评估报告。
4. 准备 5 分钟与 15 分钟演示流程。
5. 简历内容严格使用实测数据并区分成果与设计目标。

## 发布门槛

- 双 Engine 实例可用，运行中会话可从最近安全检查点恢复。
- 已确认事件 RPO 为 0。
- 幂等工具重复执行测试无重复副作用。
- 审计与工具调用对账完整率 100%。
- etcd watch 中断和 compaction 可自动恢复。
- MCP、RAG、多 Agent 均有真实 E2E。
- 所有成果能够从干净环境复现。

## 进度取舍原则

若进度不足，依次保留：

1. 状态机、幂等、审计和恢复。
2. 可观测性、压测和故障演练。
3. MCP 完整闭环。
4. RAG 基础检索。
5. Supervisor。

可以削减 reranker、复杂 UI、沙箱和完整多租户；不能削减可靠性验证后继续宣称高可用。
# Aegis Agent Platform 实施计划

> **执行约束：** 后续会话必须使用 `executing-plans` skill，按阶段执行；每完成一个阶段必须运行验收、提交并停止，等待人工审查后才能进入下一阶段。

**目标：** 在现有单 Agent MVP 基础上，用 8–10 周建设一个面向 BAT 后端/Agent 平台岗位、可运行、可恢复、可观测、可压测的高可靠 Agent 执行控制面。

**架构方案：** 保留并工程化现有自研 ReAct 执行器。Java 负责配置与流量入口，Go 负责执行状态机；PostgreSQL 保存运行事件与检查点，Redis 提供租约、限流和幂等去重，etcd 提供工具目录，Kafka 承担知识库异步入库。系统采用 at-least-once 事件语义，副作用工具通过幂等键实现可控去重，不承诺无法证明的 exactly-once。

**技术栈：** Go 1.25、Java 17、Spring Boot 3.3、gRPC、PostgreSQL 16 + pgvector、Redis 7、etcd 3.5、Kafka、OpenTelemetry、Prometheus、Grafana、Docker Compose、Kubernetes。

---

## 一、现状基线

当前仓库约完成目标的 35%–40%：

- 已完成：ReAct 循环、工具并发调用、循环检测、上下文压缩、gRPC Streaming、Java SSE、Agent CRUD、etcd HTTP 工具注册。
- 部分完成：工具审计、危险操作确认、Redis 会话锁、Prometheus。
- 尚未完成：MCP、RAG、多 Agent、跨实例恢复、OTel、压测、故障演练、安全鉴权。

不得把设计目标写成已实现成果。500 并发、跨实例恢复、MCP、RAG、多 Agent 等能力只有通过自动化验收后才允许写入简历成果。

## 二、可靠性语义

- Chat 请求：at-least-once，通过 `request_id` 去重。
- 流式事件：at-least-once，通过 `event_seq` 去重和续传。
- 会话恢复：只从 LLM/工具调用前后的安全检查点恢复。
- 只读工具：允许受控重试。
- 副作用工具：必须携带幂等键；执行结果不确定时进入人工对账，禁止盲目重试。
- PostgreSQL：持久化事实源。
- Redis：租约、限流、缓存和去重；故障时 fail-closed，禁止无锁执行。
- etcd：动态工具目录；故障时保留最近一次有效快照，暂停配置更新。
- Kafka：知识库异步任务；故障不得影响核心 Chat 链路。

## 三、阶段计划

### 阶段 0：建立可信工程基线

**目标：** 让项目可版本管理、可构建、可测试、可复现。

**主要任务：**

1. 初始化 Private GitHub 仓库、主分支保护思路和 Conventional Commits。
2. 完善 `.gitignore`，清理构建产物和本地敏感配置。
3. 固定 Go、Java、Maven、Docker 版本，并补充环境模板。
4. 验证 Go 单测、Java 测试、构建和 Docker Compose 配置。
5. 建立 GitHub Actions，执行 Go、Java 与基础静态检查。
6. 修订 README，明确已实现、规划中、快速启动和验证命令。

**验收：**

- `go test ./...` 通过。
- `mvn test` 通过。
- `mvn package -DskipTests` 通过。
- `docker compose config` 通过。
- GitHub Actions 配置语法正确。
- 干净环境可按 README 启动基础设施、Go Engine 和 Java Admin。

### 阶段 1：执行协议与持久化状态机

**目标：** 建立后续 HA 所需的稳定协议和持久化模型。

**主要任务：**

1. 为 `AgentRequest` 增加 `request_id`、`run_id`。
2. 为 `AgentEvent` 增加 `event_seq`，增加按序号续传能力。
3. 定义 PENDING、RUNNING、WAITING_CONFIRM、SUCCEEDED、FAILED、CANCELLED、RECOVERING 状态。
4. 新增 `agent_runs`、`run_events`、`run_checkpoints`、`tool_invocations`、`outbox_events`。
5. 将 ReAct 循环重构为显式状态机，保留循环检测、预算和上下文压缩。
6. Agent 发布时保存不可变定义快照及哈希。

**验收：**

- 相同 `request_id` 只创建一个 run。
- 状态转换都有单元测试和持久化记录。
- proto 前后兼容测试通过。
- 数据库迁移可正向执行并可在测试环境回滚。

### 阶段 2：跨实例恢复与流式续传

**目标：** 两个 Engine 实例下支持故障切换和安全点恢复。

**主要任务：**

1. 实现 Redis owner lease、续租和 fencing token。
2. 在每个安全步骤保存执行 checkpoint。
3. 实现持久化事件序号和 SSE `Last-Event-ID` 续传。
4. 拆分 Java Chat 桥接中的命令、gRPC、事件转发和恢复职责。
5. 增加优雅停机、readiness 和恢复扫描。
6. Compose 启动两个 Engine，并通过 gRPC 负载均衡器转发。

**验收：**

- kill 当前 owner 后，运行中会话在 30 秒内从安全点恢复。
- SSE 断线重连无事件缺口，允许重复但不可丢失。
- Redis 不可用时拒绝不安全执行。
- fencing token 可阻止旧 owner 继续写入。

### 阶段 3：工具可靠性与控制面一致性

**目标：** 消除重复副作用、审计缺失和 DB/etcd 双写风险。

**主要任务：**

1. 审计日志写入 PostgreSQL。
2. 定义 PREPARED、RUNNING、SUCCEEDED、FAILED、UNKNOWN 工具调用状态。
3. 实现幂等键模板、去重存储和 HTTP `Idempotency-Key` 透传。
4. UNKNOWN 结果禁止自动重试。
5. 使用事务 Outbox 同步工具配置到 etcd，并增加对账任务。
6. etcd watch 从明确 revision 开始，处理中断与 compaction。
7. 远程 HTTP 工具补齐 SSRF、DNS rebinding、Schema 和响应大小限制。

**验收：**

- 同一幂等工具调用重放 1000 次，仅产生一次副作用。
- DB 成功、etcd 失败后最终自动一致。
- etcd compact 后自动全量 resync。
- 工具调用与审计记录对账完整率 100%。

### 阶段 4：安全、过载保护与可观测性

**目标：** 系统在依赖故障和高负载下行为可控。

**主要任务：**

1. Spring Security JWT，支持 ADMIN、DEVELOPER、VIEWER。
2. gRPC TLS，Secret 只保存引用。
3. LLM 429/5xx 退避、熔断和模型并发隔离。
4. 全局、用户、Agent、模型四级限流。
5. 有界事件队列、慢消费者策略和最大并发 session。
6. 建立 `agent.run`、`llm.call`、`tool.call`、`rag.search` OTel span。
7. 增加 session、迭代次数、工具成功率、首事件延迟、token 消耗等 Prometheus 指标。

**验收：**

- 日志和 trace 不泄露凭证。
- LLM 故障不会形成重试风暴。
- 过载时返回明确错误，不持续创建 goroutine 或线程。
- Grafana 能定位一次完整 Agent 调用的延迟与错误来源。

### 阶段 5：MCP 接入

**目标：** 使用官方 Go SDK 接入可动态发现的标准工具。

**主要任务：**

1. 使用官方 `modelcontextprotocol/go-sdk` 稳定版。
2. stdio 用于本地 MCP Server，Streamable HTTP 用于远程 Server。
3. 实现协议协商、工具发现、调用、超时和健康检查。
4. stdio 子进程崩溃自动拉起，连续失败后熔断。
5. 工具统一命名为 `mcp__server__tool`。
6. 新增 demo MCP Server 和协议契约测试。

**验收：**

- MCP Server 上线后无需重启 Engine 即可发现工具。
- 断线、进程崩溃、协议不兼容和超时均有确定状态与指标。
- 旧 HTTP+SSE 仅作为兼容能力，不作为主方案。

### 阶段 6：RAG 混合检索 MVP

**目标：** 完成可评估的知识库入库与检索闭环。

**主要任务：**

1. 新增 `agent-ingest`，消费 Kafka `doc.ingest`。
2. 使用 Outbox/Inbox 防止重复入库。
3. 支持 Markdown、PDF、Word 基础解析与标题感知切片。
4. 写入 pgvector HNSW 和 PostgreSQL 全文索引。
5. 实现向量检索、关键词检索、RRF 融合和来源引用。
6. 建立约 100 条固定评估集，统计 Recall@5、MRR 和拒答率。

**验收：**

- 重复消息不会产生重复 chunk。
- 10 万 chunk 下检索 p95 目标小于 300ms。
- Recall@5 目标不低于 0.80；未达标时再决定是否引入 reranker。

### 阶段 7：Supervisor-Worker

**目标：** 支持单层、有预算约束的多 Agent 委派。

**主要任务：**

1. Worker 作为 `delegate_to_xxx` 工具提供给 Supervisor。
2. Worker 使用独立上下文和固定版本快照。
3. 禁止 Worker 继续委派。
4. 设置总 token、总超时、最大并发 worker 硬限制。
5. Worker 失败作为结构化 observation 返回 Supervisor。
6. 建立运维助手和竞品调研助手两个演示场景。

**验收：**

- 不允许嵌套委派。
- 并发 Worker 不突破预算和超时。
- Worker 超时、失败、取消不会造成资源泄漏。

### 阶段 8：系统验证与部署

**目标：** 用数据和故障演练证明可靠性。

**主要任务：**

1. 补齐 Go、JUnit、Testcontainers、gRPC/SSE 契约和真实模型 E2E。
2. 演练 Engine 宕机、Redis 中断、etcd compaction、LLM 429 和网络抖动。
3. 执行 50、100、200、500 并发阶梯压测。
4. 增加 K8s Deployment、Service、PDB、readiness 和滚动升级配置。
5. 完成 PostgreSQL 备份恢复演练和 runbook。

**验收：**

- 双 Engine 下单实例故障不影响新请求。
- 已确认持久化事件 RPO 为 0。
- 压测错误率低于 1%，无持续资源泄漏。
- 简历只记录实际通过的并发、延迟和恢复数字。

### 阶段 9：面试材料与收尾

**目标：** 将技术实现沉淀为可复现、可追问的面试材料。

**主要任务：**

1. 输出架构图、时序图、故障模型图。
2. 编写自研 ReAct、Go+Java、PG 事件存储、at-least-once 四份 ADR。
3. 整理压测、故障演练和 RAG 评估报告。
4. 准备 5 分钟和 15 分钟演示流程。
5. 编写简历项目描述与高频追问答案。

**验收：**

- 干净环境可复现实验和演示。
- 每项简历成果都有代码、测试、指标或报告作为证据。

## 四、阶段停机与交接规则

每个阶段结束必须执行：

1. 运行该阶段全部单元、集成、构建和验收命令。
2. 检查 Git diff，确保不包含密钥、构建产物和无关变更。
3. 更新本计划中的阶段状态与实际结果。
4. 使用专业 Conventional Commit 提交并推送阶段分支。
5. 输出：实现内容、验证结果、遗留风险、下一阶段入口。
6. 停止操作，等待人工审查和继续指令。

若遇到依赖缺失、基础测试失败、权限问题或方案需要改变，必须立即停止并报告，不得绕过验证继续执行。

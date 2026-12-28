# Aegis Agent Runtime

[![CI](https://github.com/kiki3231/aegis-agent-platform/actions/workflows/ci.yml/badge.svg)](https://github.com/kiki3231/aegis-agent-platform/actions/workflows/ci.yml)

**LLM Agent 的持久化执行运行时：崩溃可续跑，副作用可审计，多租户可控。**

> 这不是一个 Agent，是让你的 Agent 跑在上面的地方。

`Aegis` 意为“守护之盾”。本仓库把 Agent 的工具调用、超时、重试、审计和故障恢复做成可复用的**执行控制面**——既不是只包一层 LLM API，也不是一个替你干活的 Agent。Agent 能做什么由你接进来的工具决定，这里负责的是它在故障下怎么表现。

控制面用 Java（HTTP / JWT / SSE），执行面用 Go（自研 ReAct）。当前版本可在本机 Compose 上完整演示到 Supervisor、RAG 入库与系统验证；**不是**托管云生产就绪。

## 目录

- [这是什么](#这是什么)
- [面向群体](#面向群体)
- [解决什么问题](#解决什么问题)
- [与同类项目的关系](#与同类项目的关系)
- [能力边界](#能力边界)
- [架构](#架构)
- [仓库结构](#仓库结构)
- [环境要求](#环境要求)
- [快速启动](#快速启动)
- [接口速查](#接口速查)
- [本机验证](#本机验证)
- [文档索引](#文档索引)
- [实施阶段](#实施阶段)
- [协作规范](#协作规范)
- [安全说明](#安全说明)

## 这是什么

一个**自托管的 Agent 执行运行时**：你通过 REST 接口定义 Agent（系统提示词、模型、可用工具、知识库、单 Agent 还是 Supervisor 模式），发布一个不可变版本，然后通过 SSE 发起对话；真正的 ReAct 循环跑在独立的 Go 执行引擎里，运行状态、事件流、工具调用审计全部落 PostgreSQL。

它和「调用 LLM 的一个后端服务」的区别在于，把 Agent 执行当成**有状态的分布式任务**来做：每个 run 有 Redis lease + fencing token 归属、在安全边界写 checkpoint、引擎挂了由后台 scanner 扫出来续跑、SSE 断线可按 `Last-Event-ID` 续传、工具调用结果处于 `UNKNOWN` 时禁止盲目重试而是转人工对账。

三个可独立部署的服务：

- **agent-admin**（Java 17 / Spring Boot）— 对外 HTTP 入口。JWT + RBAC、Agent CRUD 与版本发布、SSE 网关、HITL 确认、知识库上传、Outbox→etcd 工具目录同步。
- **agent-engine**（Go 1.26.12）— gRPC 执行引擎。自研 ReAct 步骤机、工具与 MCP 调用、RAG 混合检索、lease / checkpoint / 恢复、四级限流。
- **agent-ingest**（Go）— Kafka 消费者。Markdown 文档切片 → Embedding → 写 pgvector，与对话链路解耦。

## 面向群体

**适合：**

| 人群 | 能从中拿到什么 |
| --- | --- |
| 想落地内部 Agent 但不接受黑盒 SaaS 的后端团队 | 全套自托管代码：数据不出内网，工具调用可审计，RBAC 到接口粒度，Agent 版本发布可追溯 |
| 学习分布式系统 / Agent 基础设施的工程师 | 一个可跑通的参考实现：gRPC 流式、Redis lease + fencing、checkpoint 恢复、at-least-once 事件、Outbox、熔断退避、OTel 全链路 |
| 需要作品集或架构评审材料的求职者 | 每个阶段都有 baseline 报告、ADR、故障演练记录与压测原始数据，结论都标注了环境限定，不靠口头宣称 |
| 想给现有系统加「可控 Agent 执行层」的架构师 | 控制面 / 执行面已经切开，Engine 只认 gRPC 协议，可以替换掉 Java 控制面自己接 |
| 需要接入 MCP 生态的团队 | 官方 Go SDK 宿主实现，stdio 与 Streamable HTTP 双通道，通过 etcd 热接入不重启引擎 |

**不适合：**

- 只想快速搭一个聊天机器人 Demo —— 用 Dify / FastGPT 快得多，本项目要起 Postgres、Redis、etcd、Kafka 和两个语言栈。
- 需要可视化拖拽编排画布 —— 本项目提供简洁的 React 控制台（`agent-console/`，构建后由 `agent-admin` 在 `http://localhost:8080/` 直接托管），但不做节点连线编排画布。
- 需要托管云的 SLA / RTO / RPO 承诺 —— 所有可靠性数字都是本机 Compose 环境记录，见[安全说明](#安全说明)。
- 需要 PDF / Word 解析、exactly-once 语义、嵌套 Supervisor —— 明确不做，见[能力边界](#能力边界)。

## 解决什么问题

平台针对的是「Agent 从 Demo 走向线上」时暴露出来的一类工程问题，而不是提示词效果问题：

| 你会遇到的情况 | 本项目的机制 | 代码位置 |
| --- | --- | --- |
| Agent 跑到第 5 步进程被杀，会话就丢了 | 在 LLM / 工具安全边界写 checkpoint；后台 Scanner 每 10s 扫失联 run，标记 `RECOVERING` 后从 checkpoint 续跑 | `agent-engine/internal/planner/checkpoint.go`、`internal/recovery/` |
| 两个引擎实例同时跑同一个 run，工具被调了两次 | Redis lease + fencing token 独占 run 归属；Redis 不可用直接 fail-closed 拒绝执行，绝不降级成无锁 | `agent-engine/internal/lease/` |
| 工具调用超时，不知道对方到底执行了没有 | 工具审计状态机把这种情况记为 `UNKNOWN`，禁止自动重试，转人工对账 | `agent-engine/internal/toolinv/` |
| 前端网络抖动，SSE 断了要从头再来 | 事件带单调递增 `event_seq`，重连时用 `Last-Event-ID` 或 `resumeFromSeq` 续传 | `agent-engine/internal/server/seq.go`、`agent-admin/.../ChatSseRelay.java` |
| Agent 陷入死循环反复调同一个工具 | 最大迭代上限、重复工具调用检测、收敛指令注入、token 预算硬限 | `agent-engine/internal/planner/react.go` |
| 危险工具（如写操作）不敢让模型自己决定 | HITL：引擎发 `confirm_request` 事件挂起，等 `POST /api/v1/chat/confirm` 应答 | `ConfirmHub` + `ConfirmToolCall` RPC |
| 谁改了提示词、线上跑的是哪一版 | Agent 版本发布冻结，发布后不可变；发布动作需要 `ADMIN` 角色 | `agent-admin/.../AgentController.java` |
| 加一个工具就要改代码重新发版 | 工具目录走 etcd 动态下发（Admin 侧 Outbox 保证一致），MCP server 可热 Attach / Detach | `internal/tool/etcdstore/`、`internal/tool/mcp/manager.go` |
| 一个用户把整个平台的额度打满 | 全局 / 用户 / Agent / 模型四级限流 + 有界事件队列过载保护 | `agent-engine/internal/ratelimit/`、`internal/eventq/` |
| 文档入库拖垮在线对话 | 入库走 Kafka `doc.ingest` 异步链路，ingest 服务故障不影响 Chat | `agent-ingest/` |
| 出问题不知道卡在哪一步 | OTLP → Collector → Tempo 全链路追踪，Prometheus 业务指标，Grafana 自动 provisioning | `deploy/` |

## 与同类项目的关系

本项目不是上述任何一类的替代品，定位是**它们之间缺的那一层**：编排框架不管进程挂了怎么办，低代码平台不把执行期可靠性暴露给你控制。

| 类别 | 代表项目 | 相同之处 | 本项目的差异 |
| --- | --- | --- | --- |
| 低代码 Agent 平台 | Dify、Coze、FastGPT | 都有 Agent 配置、知识库、工具、对话前端 | 它们重编排 UI 与生态，上手快；本项目重执行期可靠性（lease、checkpoint、审计状态机、恢复），没有可视化画布，需要写代码和起中间件 |
| Agent 编排框架 | LangGraph、AutoGen、CrewAI | 都有 ReAct 循环、多 Agent 协作、工具抽象 | 它们是跑在你进程里的库；本项目是控制面 / 执行面分离的服务，ReAct 自研不依赖任何框架（[ADR 0001](docs/adr/0001-self-hosted-react.md)），多 Agent 只做单层 Supervisor→Worker |
| 持久化执行引擎 | Temporal、Restate | 都有 lease、fencing、checkpoint、at-least-once、故障续跑 | 借鉴了同一套思路，但只服务 Agent 执行这一个场景，语义更窄也更贴合 ReAct 步骤边界；不是通用工作流引擎，没有 Workflow DSL |
| 模型网关 | LiteLLM、One API | 都通过 OpenAI 兼容协议接 LLM | 不做多模型路由、计费、Key 池；只接一个 LLM，带熔断退避与 Mock 降级 |
| MCP 生态 | MCP 官方 SDK 与各类 server | 使用官方 Go SDK | 本项目是 MCP **宿主**（host），把外部 server 的工具映射为 `mcp__server__tool` 注入 ReAct；仓库内的 `cmd/mcp-demo-server` 只用于契约联调 |
| RAG 系统 | RAGFlow、LlamaIndex | 都有切片、Embedding、混合检索 | 检索能力刻意做窄：仅 Markdown，向量 + 全文 + RRF 融合，够 Agent 用即可，不做文档解析生态 |

一句话概括：**如果你想要的是「快速做出一个 Agent」，选 Dify；如果你想要的是「搞清楚一个 Agent 平台在故障下应该怎么表现，并且自己掌控这套代码」，看这个项目。**

## 能力边界

**已经落地（有代码与 baseline / 演练记录）：**

| 领域 | 内容 |
| --- | --- |
| 执行 | 单 Agent ReAct；最大迭代、重复工具检测、收敛指令；步骤检查点 |
| 工具 | 内置 `calculator`、只读 `http_request`、`rag_search`；并发、独立超时、受控重试、级联取消 |
| MCP | 官方 Go SDK（stdio / Streamable HTTP）；命名 `mcp__server__tool`；Outbox→etcd 动态接入；stdio 熔断拉起 |
| 控制面 | Agent CRUD、版本发布冻结、会话消息落库；HITL 确认 / 取消会话；JWT（ADMIN / DEVELOPER / VIEWER） |
| 可靠性 | Redis lease + fencing（fail-closed）；SSE `Last-Event-ID` 续传；工具审计状态机（`UNKNOWN` 禁止盲目重试） |
| 多 Agent | 单层 Supervisor→Worker（`delegate_to_*`）；Worker 禁止再委派；共享 token / 并发预算 |
| RAG | Kafka `doc.ingest` → `agent-ingest` → pgvector；向量 + 全文 + RRF；仅 Markdown |
| 观测 | OTLP → Collector → Tempo；Prometheus 业务指标；Grafana 自动 provisioning |
| 验证拓扑 | Compose 双 Engine + Envoy（`:50050`）；Kind 清单与滚动演练记录 |

**明确不做或不宣称：**

- PDF / Word 入库；生产 Recall@5、检索 p95 SLA
- Envoy TLS 终结与证书轮换；生产 IdP（当前为开发换票）
- exactly-once；嵌套 Supervisor
- 托管云 RTO / RPO；多小时 soak「无泄漏」
- 可靠性与容量验证请以 `scripts/drills/` 实测记录与 `docs/loadtest/` 说明为准，勿写成生产 SLA。

硬约束（与 [ADR](docs/adr/README.md) 一致）：自研 ReAct；事件 **at-least-once**；Redis **fail-closed**；工具结果 `UNKNOWN` 需人工对账。

## 架构

```text
客户端
  │  HTTP + SSE + JWT
  ▼
agent-admin :8080          Kafka doc.ingest
  │  gRPC Chat 流              │
  ├─ 本机 Engine :50051        ▼
  └─ 或 Envoy :50050 ──► engine-a / engine-b     agent-ingest :9093
                              │                        │
                    PostgreSQL :5433 / Redis :6380 / etcd :2379 / pgvector
                              │
                    OTel Collector → Tempo ; Prometheus → Grafana :3000
```

| 组件 | 负责 | 不负责 |
| --- | --- | --- |
| `agent-admin` | 鉴权、Agent 发布、SSE、HITL、知识库上传、Outbox→etcd | 不跑 ReAct，不持有 run lease |
| `agent-engine` | 状态机、lease、检查点、工具 / MCP / RAG、委派 | 不对外提供业务 REST CRUD |
| `agent-ingest` | 消费入库任务、切片、Embedding、写 pgvector | 故障不得拖垮 Chat；不做 PDF/Word |

Admin 与 Engine 共享 PostgreSQL。Engine 负责写入运行状态和事件，Admin 只读查询已授权会话的请求身份、成功运行与顶层事件，幂等保存用户消息、工具历史和最终回答。已有数据库升级前请阅读 [007–009 迁移说明](docs/runbooks/message-completions-upgrade.md)，初始化脚本不会自动升级已有数据卷。

分层图与时序见 [docs/architecture](docs/architecture/README.md)。Go / Java 边界见 [ADR 0003](docs/adr/0003-go-java-boundary.md)。

## 仓库结构

```text
.
├── agent-console/  # React + TypeScript + Vite：控制台前端（构建输出至 agent-admin static）
├── agent-engine/   # Go：执行引擎、MCP、RAG 检索、压测命令
├── agent-admin/    # Java：管理面、JWT、SSE 网关
├── agent-ingest/   # Go：知识库异步入库（Compose 服务 ingest）
├── proto/          # gRPC 协议（生成物提交入库；漂移由 CI 检查）
├── data/           # 建表、迁移、演示种子
├── deploy/         # Compose、Envoy、观测栈、Kind 清单
├── docs/           # 架构、ADR、baseline、演练、压测、演示
├── scripts/        # 故障演练脚本
└── tips/           # Windows / 本机依赖排障
```

## 环境要求

- Go 1.26.12 或更新兼容的安全修复版本（以两个 Go 模块的 `go.mod` 为准）
- JDK 17、Maven 3.9+
- Docker Engine / Docker Desktop 25+、Compose v2
- 可选：`make`（Git Bash / scoop）；修改 `proto/agent.proto` 时才需要 `protoc`

完整基线见 [docs/development/environment.md](docs/development/environment.md)。

## 快速启动

以下在 Windows PowerShell 下验证。**不需要 LLM API Key**：未配置 `LLM_BASE_URL` / `LLM_API_KEY` 时 Engine 自动使用 Mock LLM，工具调用链路照样跑通，适合先看清楚系统行为。

四步概览：配置 `.env` → 起 Compose 依赖 → 起本机 Engine 与 Admin → 换票发布一个 Agent 并在调试页对话。

Compose 会拉起依赖、入库服务、观测栈，以及双 Engine + Envoy。Admin 默认连本机 `:50051`，因此再启动一个本地 Engine 用于调试；与容器内 Engine **不抢端口**。

### 1. 配置

```powershell
Copy-Item .env.example .env
```

修改 `.env` 中的密码与密钥。`.env` 已被 Git 忽略，不要提交。

配置项分组（键名与含义见 `.env.example` 内注释）：本地基础设施、Java 控制面、JWT 鉴权、内部 gRPC TLS、四级限流、有界事件队列、Go 执行引擎、RAG ingest、Embedding。

### 2. 基础设施

```powershell
docker compose -f deploy/docker-compose.yml up -d
docker compose -f deploy/docker-compose.yml ps
```

首次会执行 `deploy/init.sql`（含 `calculator` / `http_request` / `rag_search` 种子）。已有数据卷先备份并按 [升级说明](docs/runbooks/message-completions-upgrade.md) 执行增量迁移，重启不会补充新字段。只有明确可丢弃的本地数据卷才使用会清空数据的 `down -v` 重建。

常用端口：

| 服务 | 地址 |
| --- | --- |
| PostgreSQL | `localhost:5433` |
| Redis | `localhost:6380` |
| etcd | `localhost:2379` |
| Kafka（宿主机） | `localhost:9094` |
| ingest 健康检查 | `http://localhost:9093/healthz` |
| Envoy gRPC LB | `localhost:50050` |
| Grafana | `http://localhost:3000`（账号见 `.env` 的 `GRAFANA_ADMIN_*`） |
| Prometheus | `http://localhost:9090` |

### 3. 本机 Engine 与 Admin

```powershell
Set-Location agent-engine
go run ./cmd
```

另开终端：

```powershell
Set-Location agent-admin
mvn spring-boot:run
```

| 进程 | 地址 |
| --- | --- |
| 本机 Engine gRPC | `localhost:50051` |
| Engine metrics / health | `http://localhost:9091/metrics`、`/readyz` |
| Admin HTTP | `http://localhost:8080` |
| 控制台页面 | `http://localhost:8080/`（兼容 `/debug.html` 重定向） |
| Actuator | `http://localhost:8080/actuator/health` |

若要用 Compose 内双 Engine，不要再起本机 `go run`，并把 `.env` 中 `AGENT_ENGINE_GRPC_TARGET` 设为 `localhost:50050`。

Makefile 等价命令：`make up`、`make engine`、`make admin`、`make ingest`。

### 4. 换票并发布演示 Agent

创建与发布接口需要 JWT；**发布**需要 `ADMIN`。开发换票（`JWT_DEV_LOGIN_ENABLED=true`）：

| 用户 | 密码 | 角色 |
| --- | --- | --- |
| `admin` | `admin` | ADMIN |
| `developer` | `developer` | DEVELOPER |
| `viewer` | `viewer` | VIEWER |

```powershell
$login = Invoke-RestMethod -Uri http://localhost:8080/api/v1/auth/token -Method POST `
  -ContentType 'application/json' `
  -Body '{"username":"admin","password":"admin"}'
$token = $login.access_token
$headers = @{ Authorization = "Bearer $token"; 'Content-Type' = 'application/json' }

$agent = Invoke-RestMethod -Uri http://localhost:8080/api/v1/agents -Method POST `
  -Headers $headers `
  -Body '{"name":"demo","systemPrompt":"你是助手，可调用计算器。","model":"deepseek-chat","toolIds":[1,2]}'

Invoke-RestMethod -Uri "http://localhost:8080/api/v1/agents/$($agent.id)/publish" -Method POST `
  -Headers $headers `
  -Body '{"version":1}'
```

打开 [`http://localhost:8080/`](http://localhost:8080/)，登录 `admin / admin` 后可在「快速引导」一键创建演示 Agent，或在「对话调试」发送「帮我算 (2+3)*4」观察完整的 ReAct 事件流。

前端热更新开发：

```powershell
Set-Location agent-console
npm install
npm run dev   # http://localhost:5173（已代理 /api 与 /actuator 至 :8080）
```

构建生产静态资源（输出至 `agent-admin/src/main/resources/static/`）：`make console` 或 `npm run build`。

更多演示：

- Supervisor（运维助手 / 竞品调研）：[`docs/demos/stage-7-supervisor.md`](docs/demos/stage-7-supervisor.md)，种子 `data/seed-stage7-supervisor.sql`
- RAG 入库 → 检索：[`docs/demos/r1-rag-ingest.md`](docs/demos/r1-rag-ingest.md)

### 5. 常见启动问题

| 现象 | 原因与处理 |
| --- | --- |
| Engine 启动即退出，日志提示 lease 不可用 | Redis 没起来。这是设计上的 fail-closed，不是 bug；先确认 `localhost:6380` 可连 |
| Chat 返回 `LEASE_UNAVAILABLE` | 同上，Redis 中断期间拒绝执行 |
| 接口返回 401 `invalid_token` | Token 过期或未带 `Authorization: Bearer`；重新换票 |
| 发布接口 403 | 当前用户不是 `ADMIN` |
| 建表报错 / 字段缺失 | 先备份并核对 `data/migrations/`，按 [007–009 迁移说明](docs/runbooks/message-completions-upgrade.md) 升级已有库。只有明确可丢弃的本地数据卷才使用 `down -v` 重建，该操作会清空数据 |
| Windows 上依赖装不起来 | 见 [`tips/`](tips/)：Docker、etcd、pgvector、Maven proto 排障 |

## 接口速查

**REST（agent-admin，前缀 `/api/v1`）**

| 分组 | 端点 |
| --- | --- |
| 鉴权 | `POST /auth/token` |
| Agent | `GET /agents`、`GET /agents/{id}`、`POST /agents`、`PUT /agents/{id}`、`GET /agents/{id}/versions`、`POST /agents/{id}/publish` |
| 工具 | `GET /tools`、`POST /tools` |
| 知识库 | `GET/POST /knowledge-bases`、`GET /knowledge-bases/{id}`、`GET/POST /knowledge-bases/{id}/documents`、`GET /knowledge-bases/{id}/documents/{docId}` |
| MCP | `GET/POST /mcp-servers`、`DELETE /mcp-servers/{name}` |
| 会话 | `POST /chat`（SSE）、`POST /chat/confirm`、`POST /sessions/{id}/cancel` |

免鉴权：`/`、`/debug.html`、`/static/**`、`/actuator/health`、`/actuator/info`、`/actuator/prometheus`。

**SSE 事件**（`POST /api/v1/chat`，`text/event-stream`）：`session`、`thought`、`tool_call`、`tool_result`、`confirm_request`、`token`、`done`、`error`。事件 `id` 对齐 gRPC `event_seq`，支持 `Last-Event-ID` 请求头或 body 中 `resumeFromSeq` 续传。

`session` 元数据在启动引擎前发送。共享数据库证明成功并完成历史物化后，Admin 还可发送无 `id` 的 `stream_complete` 传输控制事件，控制台内部消费该事件。它不会改变业务事件序号或 Engine 严格大于续传位置的规则。会话所有者限制与历史兼容边界见 [Admin 会话约定](agent-admin/README.md)。

**gRPC**（`proto/agent.proto`，service `AgentEngine`）：`Chat(AgentRequest) → stream AgentEvent`、`CancelSession`、`ConfirmToolCall`。

**Engine 辅助命令**（`agent-engine/cmd/`）：`loadtest`（gRPC 直打或 Admin HTTP+SSE 压测）、`rag-eval`（离线检索评估）、`mcp-demo-server`（MCP 契约联调）。

## 本机验证

```powershell
make verify
```

会检查两个 Go 模块的格式、静态分析和 race 测试，以及 Console 行为与构建、验收工具合同、Java 和 Compose 配置。PowerShell 也提供统一入口。

```powershell
pwsh -NoProfile -File scripts/verify.ps1 -CheckGeneratedAssets
```

基础命令也可分别执行。

```powershell
Set-Location agent-engine
gofmt -l .
go vet ./...
go test ./...

Set-Location ../agent-ingest
gofmt -l .
go vet ./...
go test ./...

Set-Location ../agent-admin
mvn --batch-mode --no-transfer-progress verify

Set-Location ..
docker compose -f deploy/docker-compose.yml config --quiet
```

`gofmt -l .` 不应输出文件。本机 Windows 需要可用于 race 的 CGO 工具链，普通测试不能替代 race。GitHub Actions 运行真实 PostgreSQL、Kafka、Proto Drift 和三生态依赖公告检查。完整本机验收需要专用可丢弃数据库、broker 和 Docker，配置与隔离整栈流程见[验收技能](.agents/skills/verify-aegis/SKILL.md)。

```powershell
pwsh -NoProfile -File scripts/verify.ps1 -Integration -KafkaIntegration -Security -CheckGeneratedAssets
```

## 文档索引

| 文档 | 用途 |
| --- | --- |
| [开发环境](docs/development/environment.md) | 工具版本、启动顺序 |
| [架构总览](docs/architecture/overview.md) | 分层、职责、本机拓扑 |
| [时序](docs/architecture/sequences.md) | Chat / lease / 恢复 / 委派 |
| [故障模型](docs/architecture/fault-model.md) | 与演练清单对照 |
| [ADR](docs/adr/README.md) | 已采纳的架构决策 |
| [演练清单](docs/drills/fault-drill-checklist.md) | 配合 `scripts/drills/*.ps1` 执行 |
| [压测指南](docs/loadtest/README.md) | 入口容量与压测方法 |
| [备份恢复 Runbook](docs/runbooks/postgres-backup-restore.md) | pg_dump / restore 流程 |
| [007–009 升级说明](docs/runbooks/message-completions-upgrade.md) | 已有库迁移、旧实例排空与回退边界 |
| [Admin 与 Console 诊断](docs/reviews/admin-console-contracts-20261227.md) | 本轮影响范围、验证证据与兼容限制 |
| [全项目重构报告](docs/reviews/project-wide-refactor-20261227.md) | 模块诊断、问题优先级、架构取舍和维护约束 |
| [重构交付证据](docs/reviews/delivery-20261227.md) | 最终软件版本、独立验收、性能、远程 CI 与交付状态 |
| [Kind 清单](deploy/k8s/README.md) | 本地可复现，非云生产 SLA |
| [CONTRIBUTING](CONTRIBUTING.md) | 分支、提交、合并门槛 |

## 实施阶段

核心能力均已落地（历史阶段草稿与过程性 AI 报告已清理，以当前源码、ADR 与演练脚本为准）：

| 阶段 | 主题 | 状态 |
| --- | --- | --- |
| 0 | 工程基线 | 完成 |
| 1 | 执行协议与持久化状态机 | 完成 |
| 2 | lease、检查点、SSE 续传、Compose 双 Engine | 完成 |
| 3 | 工具审计、Outbox→etcd、HTTP 安全 | 完成 |
| 4 | JWT、限流、过载保护、可观测性 | 完成 |
| 5 | MCP 接入 | 完成 |
| 6 | RAG 入库与混合检索 | 完成 |
| 7 | Supervisor-Worker | 完成 |
| 8 | 契约、演练、压测、Kind、备份恢复 | 完成 |

> 安全加固说明：已补充 PostgreSQL 存储层 `fencing_token` 校验（迁移 `006_fencing_token.sql`）、续租失败自动取消执行上下文、MCP `stdio` 仅限 `ADMIN` 注册与环境变量脱敏、MCP Streamable HTTP 默认接入 SSRF 防护、Supervisor 与 Worker 检查点隔离、gRPC/SSE 断连级联取消。

## 协作规范

见 [CONTRIBUTING.md](CONTRIBUTING.md)。Commit 使用 Conventional Commits，类型英文、说明优先中文：

```text
feat(runtime): 增加运行状态持久化
fix(tool): 阻止非幂等工具自动重试
```

## 安全说明

- 不要提交 `.env`、API Key、数据库生产密码或 MCP 凭证。
- Compose / `.env.example` 中的默认密码只用于本机。
- 开发换票必须关生产（`JWT_DEV_LOGIN_ENABLED=false`）并改接 IdP。
- 远程 HTTP 工具仍有 SSRF 防护，但整体认证与证书方案未达生产标准。
- 对外可靠性数字必须以 `docs/loadtest/`、`docs/drills/` 中的环境限定记录为准。

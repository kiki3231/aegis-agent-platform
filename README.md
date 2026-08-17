# Aegis Agent Platform

[![CI](https://github.com/kiki3231/aegis-agent-platform/actions/workflows/ci.yml/badge.svg)](https://github.com/kiki3231/aegis-agent-platform/actions/workflows/ci.yml)

`Aegis` 意为“守护之盾”。本仓库把 Agent 的工具调用、超时、重试、审计和故障恢复做成可复用的**执行控制面**，而不是只包一层 LLM API。

控制面用 Java（HTTP / JWT / SSE），执行面用 Go（自研 ReAct）。当前版本可在本机 Compose 上完整演示到 Supervisor、RAG 入库与系统验证；**不是**托管云生产就绪。

## 目录

- [能力边界](#能力边界)
- [架构](#架构)
- [仓库结构](#仓库结构)
- [环境要求](#环境要求)
- [快速启动](#快速启动)
- [本机验证](#本机验证)
- [文档索引](#文档索引)
- [实施阶段](#实施阶段)
- [协作规范](#协作规范)
- [安全说明](#安全说明)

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
- 入口压测与 kill-owner 计时是**本机 Compose 记录**，不得写成生产 SLA：  
  [`docs/loadtest/results-20260813.md`](docs/loadtest/results-20260813.md)（HTTP 入口首次 OVERLOADED @ 并发 100）、  
  [`docs/drills/records/kill-owner-rto-20260813-225823.md`](docs/drills/records/kill-owner-rto-20260813-225823.md)（墙钟 4.809s，不含活 lease TTL 等待）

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

分层图与时序见 [docs/architecture](docs/architecture/README.md)。Go / Java 边界见 [ADR 0003](docs/adr/0003-go-java-boundary.md)。

## 仓库结构

```text
.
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

- Go 1.25.x（以 `agent-engine/go.mod` 为准）
- JDK 17、Maven 3.9+
- Docker Engine / Docker Desktop 25+、Compose v2
- 可选：`make`（Git Bash / scoop）；修改 `proto/agent.proto` 时才需要 `protoc`

完整基线见 [docs/development/environment.md](docs/development/environment.md)。

## 快速启动

以下在 Windows PowerShell 下验证。Compose 会拉起依赖、入库服务、观测栈，以及双 Engine + Envoy。Admin 默认连本机 `:50051`，因此再启动一个本地 Engine 用于调试；与容器内 Engine **不抢端口**。

### 1. 配置

```powershell
Copy-Item .env.example .env
```

修改 `.env` 中的密码与密钥。`.env` 已被 Git 忽略，不要提交。

未配置 `LLM_BASE_URL` / `LLM_API_KEY` 时，Engine 使用 Mock LLM，可走通工具调用链路。

### 2. 基础设施

```powershell
docker compose -f deploy/docker-compose.yml up -d
docker compose -f deploy/docker-compose.yml ps
```

首次会执行 `deploy/init.sql`（含 `calculator` / `http_request` / `rag_search` 种子）。若沿用旧数据卷导致 schema 对不上，需要 `down -v` 后重建（会清空数据）。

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
| 调试页 | `http://localhost:8080/debug.html` |
| Actuator | `http://localhost:8080/actuator/health` |

若要用 Compose 内双 Engine，不要再起本机 `go run`，并把 `.env` 中 `AGENT_ENGINE_GRPC_TARGET` 设为 `localhost:50050`。

Makefile 等价命令：`make up`、`make engine`、`make admin`。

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

打开 [`http://localhost:8080/debug.html`](http://localhost:8080/debug.html)，Agent ID 填返回的 `$agent.id`（空库一般为 `1`），发送「帮我算 (2+3)*4」。调试页会按页上用户自动换票。

更多演示：

- Supervisor（运维助手 / 竞品调研）：[`docs/demos/stage-7-supervisor.md`](docs/demos/stage-7-supervisor.md)，种子 `data/seed-stage7-supervisor.sql`
- RAG 入库 → 检索：[`docs/demos/r1-rag-ingest.md`](docs/demos/r1-rag-ingest.md)

## 本机验证

```powershell
make verify
```

会检查 `agent-engine`、`agent-ingest` 的 `gofmt` / `vet` / 单测，以及 Java `mvn verify` 和 Compose 配置。没有 Make 时：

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

`gofmt -l .` 不应输出文件。GitHub Actions 额外执行 Go `-race` 与 Proto 生成物漂移检查；本机 Windows 未开 CGO 时不要把普通测试当成 race 结果。集成测试（Testcontainers）需 Docker，默认 CI 不跑：`make test-integration`。

## 文档索引

| 文档 | 用途 |
| --- | --- |
| [开发环境](docs/development/environment.md) | 工具版本、启动顺序 |
| [架构总览](docs/architecture/overview.md) | 分层、职责、本机拓扑 |
| [时序](docs/architecture/sequences.md) | Chat / lease / 恢复 / 委派 |
| [故障模型](docs/architecture/fault-model.md) | 与演练清单对照 |
| [ADR](docs/adr/README.md) | 已采纳的架构决策 |
| [阶段 baseline](docs/reports/) | 每阶段交付与验证命令 |
| [演练记录](docs/drills/) | failover、备份恢复、kill-owner、Kind 滚动 |
| [压测](docs/loadtest/) | 入口容量与原始 JSON |
| [Kind 清单](deploy/k8s/README.md) | 本地可复现，非云生产 SLA |
| [CONTRIBUTING](CONTRIBUTING.md) | 分支、提交、合并门槛 |

## 实施阶段

顺序以各 [`docs/reports/stage-*-baseline.md`](docs/reports/) 为准（规划稿里「MCP=阶段 6」已过时）：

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

阶段 8 之后的加固笔记（非新阶段 baseline）：[R0 可信度](docs/reports/r0-credibility-fix-notes.md)、[R1 产品链路](docs/reports/r1-product-loop-notes.md)。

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

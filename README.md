# Aegis Agent Platform

`Aegis` 意为“守护之盾”。项目目标是把 Agent 的工具调用、超时、重试、审计和恢复能力沉淀为可复用的执行控制面，而不是仅封装一次 LLM API 调用。

项目采用 Go 执行引擎与 Java 控制面的双语言架构，面向后端 / Agent 平台工程实践。

## 当前真实能力

已经实现：

- 单 Agent ReAct 循环。
- 最大循环次数、重复工具调用检测和收敛指令。
- 工具并发执行、独立超时、受控重试和级联取消。
- calculator、只读 HTTP 两个内置工具。
- gRPC server streaming 与 Java SSE 桥接。
- Agent CRUD、版本发布和会话消息落库。
- Redis 上下文结果外置、会话并发锁、lease/fencing。
- etcd 动态 HTTP 工具注册与 Outbox 最终一致。
- 工具调用审计状态机（含 UNKNOWN 禁盲目重试）与幂等去重骨架。
- JWT（ADMIN/DEVELOPER/VIEWER）、可选内部 gRPC TLS、Secret 仅存引用。
- LLM 退避熔断、四级限流、有界事件队列。
- OTel（OTLP→Collector→Tempo）、Prometheus 业务指标与 Grafana 自动 provisioning。
- 官方 MCP Go SDK（stdio / Streamable HTTP）、`mcp__server__tool`、Outbox→etcd 动态接入、stdio 熔断拉起。
- PostgreSQL、Redis、etcd、Kafka、Prometheus、Grafana、Tempo、OTel Collector 的本地 Compose 配置。

尚未实现：

- RAG 入库与检索、Supervisor-Worker（README 仍滞后；实际已到阶段 8，见各 baseline）。
- Envoy TLS 终结与生产级证书轮换。
- 入口压测与 kill-owner 计时已有 Compose 记录：`docs/loadtest/results-20260813.md`（OVERLOADED@100）、`docs/drills/records/kill-owner-rto-20260813-225823.md`（4.809s）；勿写成生产 SLA。

因此当前版本是可演示的执行控制面（至阶段 5），不应描述为已经生产就绪。

## 目录结构

```text
.
├── agent-engine/   # Go：Agent 执行引擎
├── agent-admin/    # Java：管理面与 SSE 网关
├── proto/          # gRPC 协议
├── data/           # PostgreSQL 建表和演示数据
├── deploy/         # Docker Compose 与 Prometheus 配置
├── docs/           # 实施计划、开发规范和验证报告
└── tips/           # Windows 与本地依赖排障说明
```

## 环境要求

- Go 1.25.x
- JDK 17
- Maven 3.9+
- Docker Engine / Docker Desktop 25+
- Docker Compose v2

完整说明见 [开发环境基线](docs/development/environment.md)。

## 快速启动

### 1. 准备本地配置

```powershell
Copy-Item .env.example .env
```

修改 `.env` 中的默认密码。`.env` 不会被 Git 跟踪。

### 2. 启动基础设施

```powershell
docker compose -f deploy/docker-compose.yml up -d
docker compose -f deploy/docker-compose.yml ps
```

### 3. 启动 Go Engine

```powershell
Set-Location agent-engine
go run ./cmd
```

默认监听：

- gRPC：`localhost:50051`
- Prometheus metrics：`localhost:9091/metrics`

未配置 `LLM_BASE_URL` 和 `LLM_API_KEY` 时使用 Mock LLM。

### 4. 启动 Java Admin

```powershell
Set-Location agent-admin
mvn spring-boot:run
```

默认监听：

- HTTP：`http://localhost:8080`
- 调试页：`http://localhost:8080/debug.html`
- Actuator：`http://localhost:8080/actuator/health`

### 5. 创建演示 Agent

```powershell
curl.exe -X POST http://localhost:8080/api/v1/agents `
  -H "Content-Type: application/json" `
  -d '{\"name\":\"demo\",\"systemPrompt\":\"你是助手，可调用计算器。\",\"model\":\"deepseek-chat\",\"toolIds\":[1,2]}'

curl.exe -X POST http://localhost:8080/api/v1/agents/1/publish `
  -H "Content-Type: application/json" `
  -d '{\"version\":1}'
```

打开调试页，输入 Agent ID `1`，发送“帮我算 (2+3)*4”。

阶段 7 Supervisor 演示（运维助手 / 竞品调研）见 [`docs/demos/stage-7-supervisor.md`](docs/demos/stage-7-supervisor.md)，种子：`data/seed-stage7-supervisor.sql`。

## 本地验证

```powershell
make verify
```

也可以分别执行：

```powershell
Set-Location agent-engine
gofmt -l .
go vet ./...
go test ./...

Set-Location ../agent-admin
mvn --batch-mode --no-transfer-progress verify

Set-Location ..
docker compose -f deploy/docker-compose.yml config --quiet
```

GitHub Actions 会执行相同的 Go、Java 和 Compose 基线检查。

## 开发路线

阶段顺序：

1. 可信工程基线。
2. 执行协议与持久化状态机。
3. 跨实例恢复与流式续传。
4. 工具可靠性与控制面一致性。
5. 安全、过载保护与可观测性。
6. MCP 接入。
7. RAG 混合检索。
8. Supervisor-Worker。
9. 系统验证与部署收尾。

每个阶段的验证记录见 [`docs/reports/`](docs/reports/)，故障演练与压测证据见 [`docs/drills/`](docs/drills/) 与 [`docs/loadtest/`](docs/loadtest/)。

每个阶段必须完成测试、验证报告和提交后才能进入下一阶段。

## 协作规范

分支、提交和合并规范见 [CONTRIBUTING.md](CONTRIBUTING.md)。

Commit 使用 Conventional Commits，类型使用英文，说明优先使用中文，例如：

```text
feat(runtime): 增加运行状态持久化
fix(tool): 阻止非幂等工具自动重试
```

## 安全说明

- 不得提交 `.env`、API Key、数据库生产密码或 MCP 凭证。
- Compose 中的默认密码仅用于本机开发。
- 远程 HTTP 工具和当前认证能力尚未达到生产安全标准。
- 生产可靠性声明必须以压测、故障演练和可观测数据为依据。

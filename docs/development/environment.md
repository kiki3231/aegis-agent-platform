# 开发环境基线

## 必需工具

- Git 2.45+
- Go 1.26.12 或同一受支持系列的更高安全补丁，以两个模块的 `go.mod` 为准
- JDK 17
- Maven 3.9+
- Node.js 24
- Python 3.9+
- Docker Engine / Docker Desktop 25+
- Docker Compose v2
- Protobuf Compiler，仅修改 `proto/agent.proto` 时需要；产物漂移由 CI `Proto Drift` 检查（`make proto` / `make proto-java`，见 `tips/maven-proto.md`）

CI 使用：

- GitHub Actions `actions/checkout@v7`
- `actions/setup-go@v6`
- `actions/setup-java@v5`
- Eclipse Temurin JDK 17
- `Proto Drift`：容器内 `make proto` 后 diff 预生成产物

## 本地配置

复制 `.env.example` 为 `.env` 并修改密码和外部服务地址：

```powershell
Copy-Item .env.example .env
```

`.env` 已被 Git 忽略，不得提交真实 API Key、数据库密码或 MCP 凭证。

未提供 `LLM_BASE_URL` 和 `LLM_API_KEY` 时，Go Engine 使用 Mock LLM，适合验证基础链路。

## 基础设施版本

- PostgreSQL 16 + pgvector 0.8.1
- Redis 7.4.6
- etcd 3.5.32
- Kafka 3.7.2
- Prometheus 3.13.1
- Grafana 13.1.0

业务运行时和协议依赖以 `go.mod`、`pom.xml` 与 `docker-compose.yml` 为唯一事实来源。升级版本必须单独提交并附验证结果。

## 验证命令

```powershell
make verify
```

没有 Make 时可分别执行：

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

`gofmt -l .` 不应输出任何文件。所有命令必须以退出码 0 结束。

## 启动顺序

1. `docker compose -f deploy/docker-compose.yml up -d`（含 `ingest`：Kafka `doc.ingest` → pgvector）
2. 在 `agent-engine` 目录执行 `go run ./cmd`
3. 在 `agent-admin` 执行 `mvn spring-boot:run`
4. 打开 `http://localhost:8080/`
5. RAG 上传演示见 `docs/demos/r1-rag-ingest.md`

开发环境中的默认密码只用于本机首次启动；共享或远程环境必须通过 `.env` 覆盖。

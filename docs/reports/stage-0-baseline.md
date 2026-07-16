# 阶段 0 基线验证记录

**验证日期：** 2026-07-15

**验证平台：** Windows 11 / PowerShell

**基线提交：** `dcb3746`

## 验证结果

### Go Engine

执行：

```powershell
Set-Location agent-engine
gofmt -l .
go vet ./...
go test ./...
```

结果：以上命令退出码均为 0，`gofmt -l .` 无输出。

- `internal/planner`：通过。
- `internal/tool/builtin`：通过。
- 其余包当前没有测试文件。

Linux CI 额外执行 `go test -race ./...`。本机 Windows 环境未启用 CGO，直接执行竞态检测会返回 `-race requires cgo`，因此不能将本地普通测试结果替代竞态检测结果。

### Java Admin

执行：

```powershell
Set-Location agent-admin
mvn --batch-mode --no-transfer-progress verify
```

初次执行失败，Spring Boot 插件报告 `Unable to find main class`。根因是模块中同时存在两个等价的 `@SpringBootApplication`：

- `AgentAdminApplication`
- `AgentPlatformApplication`

显式指定 `AgentAdminApplication` 后打包成功，确认启动类冲突为根因。删除重复的 `AgentPlatformApplication` 后重新执行，结果为 `BUILD SUCCESS`，退出码 0，并成功生成可执行 Spring Boot JAR。

当前 `src/test` 不存在，实际执行测试数为 0。该结果只证明 42 个 Java 源文件可以编译，不能视为业务逻辑已有测试覆盖。

### Docker Compose

执行：

```powershell
docker compose -f deploy/docker-compose.yml config --quiet
```

结果：退出码 0，Compose 配置语法有效。

随后在 Docker Desktop 4.81.0（Linux Engine，Docker 29.6.1）已启动的环境下执行：

```powershell
docker compose -f deploy/docker-compose.yml up -d
docker compose -f deploy/docker-compose.yml ps
```

结果：全部 6 个服务成功拉取并启动，退出码 0。固定版本镜像与健康检查实测通过：

| 服务 | 镜像 | 状态 |
| --- | --- | --- |
| ap-postgres | `pgvector/pgvector:0.8.1-pg16` | Up (healthy) |
| ap-redis | `redis:7.4.6-alpine` | Up (healthy) |
| ap-etcd | `gcr.io/etcd-development/etcd:v3.5.32` | Up (healthy) |
| ap-kafka | `apache/kafka:3.7.2` | Up (healthy) |
| ap-prometheus | `prom/prometheus:v3.13.1` | Up |
| ap-grafana | `grafana/grafana:13.1.0` | Up |

说明：为消除 `bitnami` 镜像的可复现性风险，本阶段将 etcd 与 kafka 切换为官方镜像并显式固定小版本；etcd 增加独立 `etcd_data` 卷。四个有状态依赖（PostgreSQL、Redis、etcd、Kafka）健康检查全部转为 healthy，跨服务链路可用性得到验证。Prometheus 与 Grafana 未定义 healthcheck，仅确认容器持续 Up。

### 敏感信息扫描

对 `api_key`、`secret`、`password`、`token` 等常见赋值模式进行扫描，未发现疑似真实长凭证。

开发默认密码仍存在于 Compose 默认值中，只允许本机使用；共享环境必须通过 `.env` 覆盖。

## 已知缺口

1. Java 侧没有自动化测试。
2. 没有真实 LLM 端到端测试。
3. 尚未验证 Go Engine 与 Java Admin 连接已启动基础设施后的端到端链路（属于阶段 1 及以后）。
4. 没有并发压测、故障注入和资源泄漏检测。
5. MCP、RAG、Supervisor、OTel 尚未实现。
6. 当前会话运行态仍在单个 Engine 内存中，尚不支持跨实例恢复。

## 结论

阶段 0 验收项全部通过：`gofmt -l`/`go vet`/`go test ./...` 通过，`mvn verify`（含 package/repackage）通过，`docker compose config` 通过，且在真实 Docker 环境下 6 个服务成功启动、4 个有状态依赖健康检查转为 healthy。原阻塞项（Docker 运行环境）已解除，阶段 0 可标记为完成。

需强调：本记录仅证明工程可构建、可测试、基础设施可启动，不构成高可用或生产就绪证明；高可用相关能力必须经后续阶段的故障演练与压测验收后才允许写入成果。

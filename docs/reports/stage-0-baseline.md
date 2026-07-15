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

随后执行：

```powershell
docker compose -f deploy/docker-compose.yml up -d
```

启动验证被本机环境阻塞：Docker Desktop Linux Engine 未运行，系统中不存在 `dockerDesktopLinuxEngine` pipe。该结果不是 Compose 配置错误。

在 Docker Desktop 启动并切换到 Linux containers 前，不能证明镜像拉取、健康检查和跨服务链路已经通过。

### 敏感信息扫描

对 `api_key`、`secret`、`password`、`token` 等常见赋值模式进行扫描，未发现疑似真实长凭证。

开发默认密码仍存在于 Compose 默认值中，只允许本机使用；共享环境必须通过 `.env` 覆盖。

## 已知缺口

1. Java 侧没有自动化测试。
2. 没有真实 LLM 端到端测试。
3. Docker Desktop 未运行，Compose 依赖和服务健康尚未验证。
4. 没有并发压测、故障注入和资源泄漏检测。
5. MCP、RAG、Supervisor、OTel 尚未实现。
6. 当前会话运行态仍在单个 Engine 内存中，尚不支持跨实例恢复。

## 结论

当前代码可作为后续工程化的编译与单元测试基线，但阶段 0 仍被 Docker 运行环境阻塞，不能标记为完成，更不构成高可用或生产就绪证明。

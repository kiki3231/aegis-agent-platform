# 阶段 5 基线验证记录

**验证日期：** 2026-07-22～2026-07-23

**验证平台：** Windows 11 / PowerShell

**阶段分支：** `feat/stage-5-mcp` → PR [#18](https://github.com/kiki3231/aegis-agent-platform/pull/18)

**工作树：** `.worktrees/phase-5-mcp`

## 本阶段交付（三批）

### 第一批：SDK + stdio 骨架 + 命名

1. 官方 MCP Go SDK：`github.com/modelcontextprotocol/go-sdk` **v1.6.1**（稳定版，非 pre）
2. `internal/tool/mcp`：`CommandTransport` 拉起、`Health(ListTools)`、命名 `mcp__server__tool`
3. 发现结果注册进现有 Registry；执行仍走 Executor / toolinv（副作用超时 → UNKNOWN，禁盲目重试）

### 第二批：Streamable HTTP + 熔断拉起 + demo/契约

4. `StreamableClientTransport` / `AttachHTTP`（远程主路径；旧 `sse` 不作主方案）
5. stdio `Supervise`：健康巡检、崩溃拉起、连续失败熔断（`State` / `ResetCircuit` / `ErrCircuitOpen`）
6. `cmd/mcp-demo-server`（`-mode=stdio|http`）与契约测试（断线、坏 endpoint、熔断、demo 调用）

### 第三批：控制面动态目录 + 指标

7. Admin：`GET/POST/DELETE /api/v1/mcp-servers`；PG `mcp_servers`；Outbox `MCP_UPSERT` / `MCP_DELETE`
8. etcd 前缀 `/agent-platform/mcp-servers/{name}`；Engine `CatalogWatcher` → `ApplySpec`（**无需重启 Engine**）
9. Prometheus：`aegis_mcp_attach_total`、`detach`、`restart`、`circuit_open`、`health_check`、`aegis_mcp_servers{state}`

## 验证结果

### Go Engine

```powershell
Set-Location agent-engine
gofmt -l .
go vet ./...
go test ./...
go build ./cmd/
go build ./cmd/mcp-demo-server/
```

结果：退出码均为 0（含 `internal/tool/mcp` stdio/HTTP/熔断/ApplySpec 契约测试）。

### Java Admin

```powershell
Set-Location agent-admin
mvn --batch-mode --no-transfer-progress verify
```

结果：`BUILD SUCCESS`。

### Compose

```powershell
docker compose -f deploy/docker-compose.yml config --quiet
```

结果：通过。

## 验收锚点对照

| 锚点 | 证据层级 | 说明 |
| --- | --- | --- |
| 动态接入 MCP Server 无需重启 Engine | **代码路径 + 单测** | CatalogWatcher / ApplySpec；Admin→Outbox→etcd；未做本机 etcd 长稳联调计时 |
| 断线、崩溃、超时、协议不兼容有确定结果 | **代码路径 + 单测** | Health 失败、`ErrProtocolIncompatible`、`ErrCircuitOpen`、Executor UNKNOWN 禁重试 |
| 官方 SDK + stdio / Streamable HTTP | **依赖 + 代码 + 单测** | go-sdk v1.6.1；demo server 双 mode |
| 工具名 `mcp__server__tool` 并入 Registry | **代码 + 单测** | Resolve(mcpServers) 过滤已有 |

## 已知缺口 / 不可宣称

1. **未实测** kill owner 后 30s RTO 端到端计时。
2. **未实测** 500 并发压测。
3. **未做** Admin→etcd→Engine 本机长稳 E2E 计时录像（链路代码已齐，联调脚本可选后补）。
4. Compose 默认仍明文 gRPC；无 Envoy TLS 终结 / 生产 CA 轮换。
5. 限流 user 维暂用 `session_id`；`rag.search` 仍为 OTel 命名占位（阶段 6）。
6. 旧 `sse` transport：控制面可写入，Engine **拒绝作为主路径**（确定错误），请用 `streamable_http`。
7. 不承诺 exactly-once；保留自研 ReAct；at-least-once；Redis fail-closed；UNKNOWN 禁止盲目重试。

## 结论

阶段 5 **MCP 接入**可标记为代码 + 自动化测试完成（三批合一分支）。动态目录与熔断语义具备单测证据；整机 etcd 联调计时与压测/RTO 仍属后续缺口。

**简历可用表述（有证据）：** 官方 MCP Go SDK；stdio / Streamable HTTP；`mcp__server__tool` 注册进自研 ReAct 工具链；Outbox→etcd 动态发现无需重启 Engine；stdio 崩溃拉起与熔断；副作用 UNKNOWN 禁盲目重试。

**不可写：** 已实测 30s RTO、500 并发、生产级 MCP 凭证轮换、exactly-once、完整 RAG。

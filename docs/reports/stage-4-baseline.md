# 阶段 4 基线验证记录

**验证日期：** 2026-07-21（文档沉淀 2026-07-22）

**验证平台：** Windows 11 / PowerShell；Docker Desktop 29.x

**阶段分支：**

- 第一批+第二批：`feat/stage-4-security-observability` → PR [#15](https://github.com/kiki3231/aegis-agent-platform/pull/15) → `9c8fd05`
- 第三批（观测闭环）：`feat/stage-4-observability-loop` → PR [#16](https://github.com/kiki3231/aegis-agent-platform/pull/16) → `59a2a31`

**工作树：** `.worktrees/phase-4-security-observability`、`.worktrees/phase-4-observability-loop`

## 本阶段交付

### 安全与过载

1. **JWT + RBAC**：ADMIN / DEVELOPER / VIEWER；dev 换票 `POST /api/v1/auth/token`
2. **内部 gRPC TLS（可选）**：默认明文；`deploy/certs` 可测证书方案；Secret 仅存 `env:` 引用
3. **LLM 429/5xx 退避、熔断与并发隔离骨架**：流式不重试
4. **四级限流**：global / user / agent / model；Redis 固定窗口；不可用 **fail-closed**（user 维暂用 session_id）
5. **有界事件队列**（`drop_tokens` / `fail_fast`）+ Admin 有界 Chat 线程池（禁无限 `new Thread`）

### 可观测闭环

6. **OTel**：`agent.run` / `llm.call` / `tool.call` / `rag.search`（占位）；`OTEL_EXPORTER_OTLP_ENDPOINT` → Collector；属性脱敏（无 API Key / Token / 工具参数原文）
7. **Prometheus 业务指标**：runs / LLM / tool 计数与耗时、首事件延迟、token、ReAct 迭代、sessions_active、限流与队列压力
8. **Compose + Grafana**：`otel-collector` + Tempo；Grafana 自动 provisioning（Prometheus + Tempo + 仪表盘）

## 验证结果

### Go Engine

```powershell
Set-Location agent-engine
gofmt -l .
go vet ./...
go test ./...
```

结果：退出码均为 0（PR #15 / #16 CI 与本地一致）。

### Java Admin

```powershell
Set-Location agent-admin
mvn --batch-mode --no-transfer-progress verify
```

结果：`BUILD SUCCESS`（含 JWT/RBAC、有界线程池相关测试）。

### Compose

```powershell
docker compose -f deploy/docker-compose.yml config --quiet
```

结果：通过（CI + 本地）。

### 本机观测闭环联调（2026-07-21）

前置：`docker compose up -d` 拉起依赖与 tempo / otel-collector / prometheus / grafana；本机 Engine：

```powershell
$env:OTEL_EXPORTER_OTLP_ENDPOINT='localhost:4317'
$env:OTEL_SERVICE_NAME='agent-engine'
$env:RATE_LIMIT_ENABLED='false'
go run ./cmd   # Mock LLM
```

一次 Mock Chat：

| 项 | 值 |
| --- | --- |
| `run_id` | `ecbb53b1-5e66-42b6-85af-535f0e253b32` |
| 终态 | SUCCEEDED |
| Tempo `traceID` | `af9aa34af5d92c19a65995aa4e8ecb17` |
| spans | `agent.run` → `llm.call`（Status OK） |
| `/metrics` | `aegis_agent_runs_total{result="ok"}=1`；run 耗时与首事件延迟直方图有样本 |
| Prometheus | 已刮取 `host.docker.internal:9091` 上的 `aegis_agent_runs_total` |
| Grafana | 数据源 Prometheus + Tempo 已 provisioning；仪表盘 **Aegis Agent Engine** 可见 |

Tempo 检索示例：

```text
{name="agent.run" && span.run.id="ecbb53b1-5e66-42b6-85af-535f0e253b32"}
```

## 验收锚点对照

| 锚点 | 证据层级 | 说明 |
| --- | --- | --- |
| 日志/trace 不泄露凭证 | **代码路径 + 单测** | `otelx.sanitize`；联调 span 仅含 model/iteration/run.id 等 |
| LLM 故障不形成重试风暴 | **代码路径 + 单测** | `llm/resilient`：有限退避 + 熔断；流式不重试 |
| 过载快速拒绝、不无限建 goroutine/线程 | **代码路径 + 单测** | 四级限流 fail-closed；有界队列；Admin 有界池 |
| Grafana 能定位一次完整调用延迟与错误来源 | **本机联调** | Tempo 按 `run.id` 展开父子 span；Grafana 延迟/错误面板 + Explore Tempo |

## 已知缺口 / 不可宣称

1. **未实测** kill owner 后 30s RTO 端到端计时。
2. **未实测** 500 并发压测。
3. Compose **默认仍明文** gRPC；无 Envoy TLS 终结；无生产 CA/证书轮换。
4. 限流 user 维暂用 `session_id`；非独立 user_id。
5. `rag.search` 仅为命名占位（阶段 6 前）。
6. 工具事件 JSON 历史字段仍可能含 arguments；**OTel span 故意不含**敏感参数。
7. 不承诺 exactly-once；保留自研 ReAct；at-least-once；Redis fail-closed；UNKNOWN 禁止盲目重试。

## 结论

阶段 4 **安全、过载保护与可观测性**可标记为代码 + 自动化 + **本机观测闭环联调**完成（PR #15 + #16）。

**简历可用表述（有证据）：** Spring Security JWT 三角色；可选内部 gRPC TLS 与 Secret 引用；LLM 退避熔断；四级限流与有界队列；OTel→Collector→Tempo 与 Prometheus/Grafana 可按 `run.id` 定位一次 Agent 调用的延迟与错误 span。

**不可写：** 已实测 30s RTO、500 并发、生产级证书轮换、exactly-once、完整 EvalOps/压测基线。

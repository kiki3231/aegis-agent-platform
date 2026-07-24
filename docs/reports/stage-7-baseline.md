# 阶段 7 基线验证记录

**验证日期：** 2026-07-25

**验证平台：** Windows 11 / PowerShell

**阶段分支：** `feat/stage-7-supervisor` → PR [#20](https://github.com/kiki3231/aegis-agent-platform/pull/20)

**工作树：** `.worktrees/phase-7-supervisor`

## 本阶段交付（三批）

### 第一批：委派骨架

1. Supervisor 将 Worker 暴露为 `delegate_to_{name}` 工具（保留自研 ReAct）
2. Worker 独立上下文（不继承 Supervisor 历史）；强制 `mode=single`、清空 `workers`（禁止嵌套委派）
3. 共享 `TokenBudget`（并发安全）+ `MULTI_AGENT_TIMEOUT` + `MAX_CONCURRENT_WORKERS` 信号量骨架
4. 配置：`SUPERVISOR_TOKEN_LIMIT`、`MAX_CONCURRENT_WORKERS`（见 `.env.example`）

### 第二批：控制面冻结与结构化失败

5. Admin Create/Update 支持 `workers`；`publish` 时解析 `agent_id` 并冻结 definition 快照
6. `ChatCommandService` 下发 workers（含嵌套 definition；Chat 路径强制 Worker `mode=single`）
7. Worker 失败/超时以 `DelegateObservation` JSON 返回（不中断 Supervisor ReAct）

### 第三批：演示场景

8. 种子 `data/seed-stage7-supervisor.sql`：运维助手（12）+ 竞品调研（15）及 Worker 10/11/13/14
9. 说明 `docs/demos/stage-7-supervisor.md`；结构校验单测（Go/Java）

## 验证结果

### Go Engine

```powershell
Set-Location agent-engine
gofmt -l .
go vet ./...
go test ./...
go build ./cmd/
```

结果：退出码 0（含 `internal/agent` 委派/预算/演示夹具单测）。

### Java Admin

```powershell
Set-Location agent-admin
mvn --batch-mode --no-transfer-progress test
```

结果：Tests run: 21，Failures: 0（含 workers 解析、冻结、演示种子形状）。

### Compose

```powershell
docker compose -f deploy/docker-compose.yml config --quiet
```

结果：通过。

## 验收锚点对照

| 锚点 | 证据层级 | 说明 |
| --- | --- | --- |
| Worker 无法再次委派 | **代码 + 单测** | `sanitizeWorkerDef`；`TestWorkerCannotRedelegate` / 演示夹具 |
| 并发 Worker 不突破预算 | **代码 + 单测** | `Limits` 信号量；`TestMaxConcurrentWorkersRespected`；共享 TokenBudget |
| Worker 超时不造成资源泄漏 | **代码 + 单测** | `AcquireWorker`/`ReleaseWorker`；超时以 observation 返回 |

## 已知缺口 / 不可宣称

1. **未实测** kill owner 后 30s RTO 端到端计时
2. **未实测** 500 并发压测
3. **未实测** 10 万 chunk 检索 p95；**未宣称** 生产 Recall@5≥0.80
4. 无真实 LLM Key 时，演示场景不保证自然语言 E2E 完整出词（结构与单测已覆盖）
5. PDF/Word；Admin→Kafka；Compose 未挂 ingest（阶段 6 延续缺口）
6. 保留自研 ReAct；at-least-once；Redis fail-closed；UNKNOWN 禁盲目重试；不承诺 exactly-once

## 结论

阶段 7 **Supervisor-Worker** 可标记为：单层委派、预算/超时/并发骨架、发布冻结、结构化失败 observation、两套演示种子 **代码与自动化测试完成**。

**简历可用表述（有证据）：** Supervisor 将 Worker 暴露为 `delegate_to_*`；Worker 独立上下文且禁止再委派；共享 token/超时/并发硬限制骨架；失败以结构化 observation 回传；发布时冻结 Worker 定义快照。

**不可写：** 已测 30s RTO、500 并发、检索 p95、生产 Recall@5、exactly-once。

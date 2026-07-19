# 阶段 3 基线验证记录

**验证日期：** 2026-07-20

**验证平台：** Windows 11 / PowerShell

**阶段分支：** `feat/stage-3-tool-reliability`

**工作树：** `.worktrees/phase-3-tool-reliability`

## 本阶段交付

1. **工具审计落库（PostgreSQL `tool_invocations`）**
   - 包：`agent-engine/internal/toolinv`（Memory + Postgres）
   - 列补齐：`call_id`、`result_body`；迁移 `data/migrations/002_tool_invocations_audit.sql`
2. **工具调用状态机**
   - `PREPARED → RUNNING → SUCCEEDED | FAILED | UNKNOWN`
   - 副作用超时/取消 → `UNKNOWN`；**禁止自动重试**，需人工对账
3. **幂等键模板 + Redis/PG 去重骨架**
   - 模板变量：`{run_id}` `{session_id}` `{tool}` `{call_id}` `{args_hash}`
   - 副作用：Redis 去重 **fail-closed**；HTTP `Idempotency-Key` 透传准备
4. **事务 Outbox → etcd**
   - Admin：工具注册与 `outbox_events` 同事务入队
   - `OutboxPublisher` 轮询 `PENDING` 写 etcd；失败保留 PENDING（最终一致）
5. **etcd watch 加固**
   - 从明确 `revision` 续 watch；断线退避重连；compaction 后全量同步并清理陈旧工具
6. **远程 HTTP 安全（`internal/tool/httpsafe`）**
   - SSRF（私网/环回/链路本地/CGNAT/localhost 变体）
   - Dial 时二次解析校验（DNS rebinding 缓解）
   - 响应体截断 8KB；参数 Schema 基础校验；禁止代理绕过

## 验证结果

### Go Engine

```powershell
Set-Location agent-engine
gofmt -l .
go vet ./...
go test ./...
```

结果：退出码均为 0。

关键包测试证据：

| 包 | 覆盖要点 |
| --- | --- |
| `internal/toolinv` | 状态机；UNKNOWN 禁重试；fail-closed；**1000 次幂等重放副作用一次**（内存骨架） |
| `internal/tool` | Executor 接线；UNKNOWN / 幂等命中 |
| `internal/tool/httpsafe` | 阻断 IP；Schema；截断；localhost |
| `internal/tool/builtin` | HTTP SSRF 拒绝 |
| `internal/tool/etcdstore` | compaction 判定；全量同步清理陈旧工具 |

### Java Admin

```powershell
Set-Location agent-admin
mvn --batch-mode --no-transfer-progress verify
```

结果：`BUILD SUCCESS`。`OutboxPublisherTest` 2 项 + 既有 `ChatControllerTest` 3 项。

### Compose

```powershell
docker compose -f deploy/docker-compose.yml config --quiet
```

结果：通过。

## 验收锚点对照

| 锚点 | 证据层级 | 说明 |
| --- | --- | --- |
| 同幂等键重放 1000 次副作用一次 | **自动化单测（内存）** | `TestTrackerIdempotentHit1000`；非分布式压测 |
| DB 成功、etcd 失败后最终一致 | **代码路径 + 单测** | Outbox PENDING 重试；无真实 etcd 宕机演练计时 |
| etcd compact 后目录恢复 | **自动化单测 + 代码路径** | `IsCompacted` / fullSync；未接真实 etcd compact 集群演练 |
| 工具调用与审计对账 | **代码路径** | Tracker Begin/Complete 写 PG；未做离线对账任务 |

## 已知缺口 / 不可宣称

1. **未做**真实 etcd compact / Outbox 故障注入端到端计时演练。
2. Schema 校验为**基础子集**（object/required/type），非完整 JSON Schema Draft。
3. DNS rebinding 为 Dial 二次校验缓解，非独立 DNS pinning 服务。
4. 阶段 2 缺口仍在：kill owner **30s RTO 端到端计时未做**；无 **500 并发**实测。
5. 无 MCP / RAG / Supervisor / OTel / JWT（阶段 4+）。
6. 不承诺 exactly-once。

## 结论

阶段 3 **工具可靠性与控制面一致性**可标记为代码与自动化验收完成：审计状态机、幂等骨架、Outbox、etcd watch 加固、HTTP SSRF 基线均有证据。

**简历可用表述（有证据）：** 工具调用经 PREPARED…UNKNOWN 状态机落库；副作用幂等键 + Redis fail-closed；配置经事务 Outbox 同步 etcd；远程 HTTP 工具具备 SSRF/DNS rebinding 缓解与响应截断。

**不可写：** 已实测 30s RTO、500 并发、完整 JSON Schema、生产级 DNS pinning、exactly-once。

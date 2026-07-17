# 阶段 1 基线验证记录

**验证日期：** 2026-07-18

**验证平台：** Windows 11 / PowerShell

**阶段分支：** `feat/stage-1-runtime-protocol`

**合并目标：** PR https://github.com/kiki3231/aegis-agent-platform/pull/10

## 本阶段交付

1. **执行协议字段（向后兼容）**
   - `AgentRequest`：`request_id` / `run_id` / `resume_from_seq`
   - `AgentEvent`：`event_seq` / `run_id` / `run_status`
   - `RunStatus` 枚举：PENDING、RUNNING、WAITING_CONFIRM、SUCCEEDED、FAILED、CANCELLED、RECOVERING
2. **持久化模型**
   - 表：`agent_runs`、`run_events`、`run_checkpoints`、`tool_invocations`、`outbox_events`
   - `agent_versions.definition_hash`
   - 迁移脚本：`data/migrations/001_run_persistence.sql`（已同步进 init 脚本）
3. **幂等建 run**
   - `runstore.CreateOrGet`：相同 `request_id` 只创建一条 run（内存 + PostgreSQL）
   - Chat：终态重放事件；进行中拒绝二次执行；事件按序号追加
4. **发布快照哈希**
   - Java `AgentService.publish` 计算并写入 `definition_hash`

## 验证结果

### Go Engine

```powershell
Set-Location agent-engine
gofmt -l .
go vet ./...
go test ./...
```

结果：退出码均为 0。

新增/覆盖包测试：

- `api/agentpb`：字段号稳定性与序列化兼容
- `internal/runstatus`：合法/非法状态转换
- `internal/runstore`：`request_id` 幂等、事件序号幂等、续传列表
- `internal/server`：`resume_from_seq` 过滤

### Java Admin

```powershell
Set-Location agent-admin
mvn --batch-mode --no-transfer-progress verify
```

结果：`BUILD SUCCESS`。当前仍无 `src/test` 业务测试，仅证明编译与打包通过。

### Proto / Compose

- GitHub Actions：Go Engine、Java Admin、Docker Compose Config 均 SUCCESS
- `docker compose -f deploy/docker-compose.yml config --quiet`：通过

### 数据库迁移（正向）

在运行中的 `ap-postgres` 上执行：

```powershell
docker cp data/migrations/001_run_persistence.sql ap-postgres:/tmp/001_run_persistence.sql
docker exec ap-postgres psql -U agent -d agent_platform -v ON_ERROR_STOP=1 -f /tmp/001_run_persistence.sql
```

结果：`ALTER TABLE` / `CREATE TABLE` 成功；重复执行仅 NOTICE skip；确认存在 `agent_versions.definition_hash` 与 `agent_runs`。

说明：Windows 管道 `Get-Content | docker exec -i` 可能破坏 SQL 换行，迁移请用 `docker cp` 或本地 `psql -f`。

### 回滚说明

本阶段使用 `IF NOT EXISTS` / `ADD COLUMN IF NOT EXISTS`，未提供自动 down 迁移。测试环境回滚方式：删除新增表并视需要移除 `definition_hash` 列（手工 SQL）。未做自动化 down 脚本。

## 已知缺口 / 延期

1. **ReAct 循环尚未重构为显式状态机**（原任务 5）。当前仍是过程式 ReAct；`RunStatus` 已在协议与 run 持久化层落地，但 planner 内部未按状态边驱动。该项明确延期到阶段 2 与安全检查点恢复一并完成，否则恢复点无法与执行步骤对齐。
2. Java 侧无自动化测试；`definition_hash` 无独立单测。
3. 终态事件重放尚未与 SSE `Last-Event-ID` 完整打通（阶段 2 范围）。
4. `run_checkpoints` / `outbox_events` / `tool_invocations` 表已建，业务写入与对账逻辑分别属于阶段 2/3。

## 结论

阶段 1 **协议与持久化基线**可标记为完成：幂等建 run、事件序号、RunStatus、迁移正向执行与 CI 均有证据。不得宣称“执行循环已是完整持久化状态机”或“已具备跨实例恢复”——后者属于阶段 2。

**简历可用表述（有证据）：** Chat 请求按 `request_id` 幂等创建 run；流式事件带单调 `event_seq`；Agent 发布写入定义哈希。

**不可写：** 跨实例故障恢复、exactly-once、完整 ReAct 状态机引擎。

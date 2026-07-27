# PostgreSQL 备份与恢复 Runbook

> 阶段 8：可复现的备份 / 恢复步骤。  
> **RPO / RTO 数字仅填写当次演练实测；未测不得写入简历。**  
> 已确认持久化事件的设计目标为 RPO=0（以 PostgreSQL 为事实源）；备份窗口内的未刷盘数据仍可能丢失——见下方语义说明。

## 适用范围

- 默认目标：Compose 服务 `ap-postgres`（`pgvector/pgvector:0.8.1-pg16`，宿主机端口 `5433`）。
- 逻辑库：`agent_platform`（用户/库名以 `.env` / compose 为准，默认 `agent` / `agent_platform`）。
- 关键表（与 run 事实相关）：`agent_runs`、`run_events`、`run_checkpoints`、`tool_invocations`、`outbox_events` 等（见 `deploy/init.sql`）。

## 语义与边界

| 项 | 说明 |
| --- | --- |
| 事实源 | PostgreSQL；事件 at-least-once，靠 `request_id` / `event_seq` 去重 |
| 备份类型 | 本 runbook 使用 `pg_dump` 逻辑备份（便捷、可移植）；非 PITR / 物理备份 |
| RPO | 逻辑备份点之后的写入在恢复后不可见；**勿把「设计 RPO=0」写成「备份恢复 RPO=0」** |
| Redis / lease | 恢复后租约状态可能与 DB 不一致；Engine 按 Redis fail-closed 与租约逻辑重新协调 |
| UNKNOWN | 副作用不确定时仍禁止盲目重试；恢复后需人工对账工具调用 |

## 快速演练（推荐脚本）

前置：`docker compose -f deploy/docker-compose.yml up -d postgres`（或全栈已 up）。

```powershell
# 在仓库根目录
.\scripts\drills\postgres-backup-restore.ps1
```

脚本会：

1. 写入一枚可识别的探针行（可选，默认启用以验证恢复）
2. `pg_dump` → `artifacts/pg-drills/<timestamp>/backup.dump`
3. 删除探针行（模拟损坏/丢失）
4. `pg_restore` / `psql` 恢复
5. 校验探针行是否回来，并把结果写入 `docs/drills/records/`

仅备份、不破坏数据：

```powershell
.\scripts\drills\postgres-backup-restore.ps1 -SkipRestore
```

## 手工步骤（与脚本等价）

### A. 备份

```powershell
$Stamp = Get-Date -Format "yyyyMMdd-HHmmss"
$OutDir = "artifacts/pg-drills/$Stamp"
New-Item -ItemType Directory -Force -Path $OutDir | Out-Null

docker exec ap-postgres pg_dump -U agent -d agent_platform -Fc -f /tmp/agent_platform.dump
docker cp ap-postgres:/tmp/agent_platform.dump "$OutDir/agent_platform.dump"
```

记录：文件路径、大小、`pg_dump` 退出码、时间戳。

### B. 恢复（演练环境）

> **警告：** 对生产库直接 restore 会覆盖数据。演练优先用临时库或确认可丢弃的本地 volume。

```powershell
# 示例：恢复到同一 compose 库（破坏性，仅本地演练）
docker exec -i ap-postgres pg_restore -U agent -d agent_platform --clean --if-exists /tmp/agent_platform.dump
# 若 dump 在宿主机：
# Get-Content $OutDir/agent_platform.dump -AsByteStream | docker exec -i ap-postgres pg_restore -U agent -d agent_platform --clean --if-exists -Fc
```

纯 SQL 文本备份时用：

```powershell
docker exec -i ap-postgres psql -U agent -d agent_platform < backup.sql
```

### C. 一致性抽检

```powershell
docker exec ap-postgres psql -U agent -d agent_platform -c "SELECT COUNT(*) AS runs FROM agent_runs;"
docker exec ap-postgres psql -U agent -d agent_platform -c "SELECT COUNT(*) AS events FROM run_events;"
# 若使用脚本探针表/行，核对 probe id 是否存在
```

## 记录模板

复制到 `docs/drills/records/postgres-backup-restore-YYYYMMDD.md`：

```text
日期：
操作者：
环境：Compose ap-postgres / 其他
备份文件：
备份大小：
步骤摘要：
恢复前观测（行数 / probe）：
恢复后观测：
是否符合期望：是 / 否
实测耗时（仅当次）：备份 ___ s；恢复 ___ s；端到端 ___ s
遗留问题：
```

## 回滚与发布关系

- 应用发布 / 回滚：见 `deploy/k8s/README.md`（`kubectl rollout undo`）。
- 数据库 schema 变更：恢复后需确认迁移版本与运行中 Admin/Engine 兼容；不兼容时先回滚应用再修库。
- 本 runbook **不**替代迁移工具；阶段 8 聚焦「能备份、能恢复、有记录」。

## 明确未宣称

- 未建立托管云自动 PITR
- 未宣称生产 RTO/RPO SLA
- 未把本演练写成「已确认事件备份窗口 RPO=0」

# 阶段 2 基线验证记录

**验证日期：** 2026-07-19

**验证平台：** Windows 11 / PowerShell

**阶段分支：** `feat/stage-2-ha-recovery`

**工作树：** `.worktrees/phase-2-ha-recovery`

## 本阶段交付

1. **Redis owner lease + fencing（fail-closed）**
   - 包：`agent-engine/internal/lease`
   - Acquire / Renew / Release / Assert；fencing token 单调递增
   - Redis 不可用：Engine **拒绝启动**；Admin session lock **fail-closed**（不再跳过锁）
2. **安全检查点**
   - `runstore.SaveCheckpoint` / `LatestCheckpoint`（Memory + Postgres）
   - ReAct 边界：`pre_llm` / `post_llm` / `pre_tool` / `post_tool`
   - 接管 lease 后加载最近检查点恢复（at-least-once，允许重做安全点）
3. **SSE Last-Event-ID 续传**
   - Java：`ChatController` 读取 `Last-Event-ID` → `resumeFromSeq`
   - Engine：终态重放；进行中先回放已持久化事件再尝试接管；`event_seq` 从 `LastEventSeq` 续编
4. **ReAct 显式步骤驱动**（阶段 1 延期项并入）
   - `StepCallLLM` / `StepExecTools` / `StepConverge` / `StepDone`
   - 与 checkpoint 恢复映射对齐；**仍是自研 ReAct**，非外部工作流引擎
5. **ChatBridge 拆分**
   - `ChatCommandService`（命令/锁/落库）
   - `ChatGrpcClient`（gRPC 流）
   - `ChatSseRelay`（SSE 转发）
   - `ChatBridgeService` 仅编排
6. **运维与双 Engine**
   - `/healthz`、`/readyz`（就绪依赖 Redis lease Ping）
   - 优雅停机：先 `not_ready` 再 gRPC GracefulStop
   - `internal/recovery`：扫描陈旧非终态 run，在租约空闲时标 `RECOVERING`
   - Compose：`engine-a` / `engine-b` + Envoy LB（宿主机 `localhost:50050`）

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
| `internal/lease` | 获取/续租/释放；fencing 挡旧 owner；Redis 不可用 fail-closed（miniredis） |
| `internal/runstore` | checkpoint 序号；幂等事件（阶段 1 延续） |
| `internal/planner` | 步骤恢复映射；既有 ReAct 行为回归 |
| `internal/recovery` | 陈旧 run 标 RECOVERING；租约仍持有时跳过 |

### Java Admin

```powershell
Set-Location agent-admin
mvn --batch-mode --no-transfer-progress verify
```

结果：`BUILD SUCCESS`。`ChatControllerTest` 3 项：`Last-Event-ID` 映射与 body 优先。

### Compose

```powershell
docker compose -f deploy/docker-compose.yml config --quiet
```

结果：通过。新增服务：`engine-a`、`engine-b`、`engine-lb`（Envoy）。

### 恢复 / fencing 证据边界

| 验收锚点 | 证据层级 | 说明 |
| --- | --- | --- |
| fencing 阻止旧 owner 写入 | **自动化单测** | `lease` miniredis：过期后新 owner token 更大，旧 Assert/Renew → `ErrFenced` |
| Redis 不可用 fail-closed | **自动化单测 + 启动路径** | lease Ping/Acquire 失败；`main` 无 Redis 则 `os.Exit(1)`；Admin 锁异常返回 `REDIS_UNAVAILABLE` |
| SSE 重连无缺口（可重复） | **协议 + 单测 + 代码路径** | `Last-Event-ID` 单测；Engine `ListEventsAfter` + `shouldEmitSeq`；at-least-once |
| kill owner 后 30s 内从安全点恢复 | **组件级 + Compose 就绪** | recovery scanner + checkpoint 接管路径有单测/代码；**未做真实双容器 kill 计时演练**。本机尝试 `docker compose build engine-a` 时 Docker Hub 拉镜像超时失败，故未完成容器级演练（见缺口） |

## 已知缺口 / 不可宣称

1. **未做**生产级「kill Engine 进程 → 另一实例 30s 内恢复」端到端计时演练（Compose 双 Engine 已配置，待合并后实测）。
2. 恢复扫描只**标记** `RECOVERING` 并释放短租约；实际继续执行仍依赖后续 Chat/SSE 重连接管。
3. 无 MCP / RAG / Supervisor / OTel 闭环（阶段 3+）。
4. 不承诺 exactly-once；简历不写未实测的“500 并发”或“30s RTO 已实测”。

## 结论

阶段 2 **跨实例恢复与流式续传能力基线**可标记为代码与自动化验收完成：lease/fencing、checkpoint、SSE 续传、步骤机、ChatBridge 拆分、readiness/恢复扫描/双 Engine Compose 均有证据。

**简历可用表述（有证据）：** Chat 流式事件支持 `Last-Event-ID`/`event_seq` at-least-once 续传；Engine 以 Redis owner lease + fencing 防止双写；LLM/工具边界写入安全检查点并可在接管后恢复。

**不可写：** 已实测 kill 后 30 秒 RTO、exactly-once、完整多 Agent HA。

## 双 Engine 本地用法（合并后）

```powershell
# 基础设施 + 双 Engine + LB
docker compose -f deploy/docker-compose.yml up -d redis postgres etcd engine-a engine-b engine-lb

# Admin 指向 LB
$env:AGENT_ENGINE_GRPC_TARGET = "localhost:50050"
```

# 故障演练清单（阶段 8）

> 目的：用可复现步骤证明可靠性语义，而不是宣称未实测数字。  
> 约束：Redis fail-closed；at-least-once；UNKNOWN 禁止盲目重试；不承诺 exactly-once。

**状态图例：** `自动化` = 仓库内可重复执行；`半自动` = 脚本 + 人工观察；`手动` = 需人工操作与记录。

---

## 总览

| ID | 场景 | 期望 | 自动化层级 | 证据落点 |
| --- | --- | --- | --- | --- |
| D1 | Redis 中断 / 不可用 | Chat 拒绝执行（`LEASE_UNAVAILABLE`），不启动无锁 ReAct | **自动化** | `go test`：`TestChatContractRedisFailClosed`、`TestRedisUnavailableFailClosed`；脚本 `scripts/drills/redis-interrupt.ps1` |
| D2 | 单 Engine 进程宕机（双实例 + Envoy） | 新请求仍可由存活实例服务；进行中 run 可按租约/恢复路径接管 | **半自动** | `scripts/drills/engine-failover.ps1` → `docs/drills/records/engine-failover-*.md`；RTO 计时 `scripts/drills/kill-owner-rto.ps1` → `kill-owner-rto-*.md`（**只写实测秒数**） |
| D3 | etcd compaction / watch 中断 | 目录可重新同步，不静默丢工具 | 手动（后续批） | 阶段 3 watcher 单测 + 本机 compose 观察 |
| D4 | LLM 429 / 熔断 | 快速失败或熔断打开，不拖垮租约续约 | 手动 / 组件单测已有 | `llm/resilient_test.go` |
| D5 | 网络抖动（Admin↔Engine） | SSE 可用 `Last-Event-ID` 续传；事件 at-least-once 可去重 | 契约单测 + 手动 | gRPC/SSE 契约测；浏览器/curl 续传 |
| D6 | PostgreSQL 不可用 | 创建 run / 追加事件失败有明确错误；不假装成功 | 手动（后续批） | 运维记录 |
| D7 | 备份恢复 | 逻辑备份可恢复；探针行/表计数一致 | **半自动** | runbook `docs/runbooks/postgres-backup-restore.md`；脚本 `scripts/drills/postgres-backup-restore.ps1` → `docs/drills/records/` |

---

## 可自动化子集（本批落地）

### D1 Redis 中断（自动化）

**契约层（默认 CI）：**

```powershell
cd agent-engine
go test ./internal/server/ -run TestChatContractRedisFailClosed -count=1
go test ./internal/lease/ -run TestRedisUnavailableFailClosed -count=1
```

期望：ERROR 载荷 `code=LEASE_UNAVAILABLE`，且不调用 LLM。

**Compose 层（半自动脚本）：**

```powershell
# 需已 docker compose up；会 stop redis 再探测 Chat/健康
.\scripts\drills\redis-interrupt.ps1
```

记录项：探测时间、返回码/错误体、是否出现无锁执行迹象（不应有）。

### D2 Engine 宕机（半自动）

前置：`deploy/docker-compose.yml` 双 Engine + Envoy 已启动。

```powershell
.\scripts\drills\engine-failover.ps1
```

脚本会 stop 一个 engine，等待 Envoy 摘除死节点，检查存活实例 `/readyz`，并对 Envoy LB（默认 `127.0.0.1:50050`）跑 gRPC Chat 探测（要求 `fail=0`），写入 `docs/drills/records/engine-failover-*.md`。  
kill-owner 墙钟见 `kill-owner-rto-20260813-225823.md`（**4.809s** / PASS）；**不得**改写成生产 30s RTO SLA。

权威 Compose+Envoy 证据示例：`docs/drills/records/engine-failover-20260728-231852.md`。

### D7 PostgreSQL 备份恢复（半自动）

```powershell
.\scripts\drills\postgres-backup-restore.ps1
```

详见 `docs/runbooks/postgres-backup-restore.md`。记录落入 `docs/drills/records/postgres-backup-restore-*.md`。

### K8s 发布 / 回滚

```powershell
.\scripts\drills\k8s-rollout.ps1          # 无集群 → BLOCKED（仍校验 kustomize）
.\scripts\drills\k8s-rollout.ps1 -Apply   # 有集群时才真正 apply + rollout undo
```

见 `deploy/k8s/README.md`；本地依赖示例见 `deploy/k8s/local-deps/`。  
权威 Kind 滚动/回滚证据：`docs/drills/records/k8s-rollout-20260729-221050.md`（PASS）。  
早期无集群尝试见 `k8s-rollout-20260729-kind-blocked.md`（BLOCKED，已被后续 PASS 覆盖为「曾失败后重试成功」）。

### 资源观测（半自动）

```powershell
# 前置：Compose 双 Engine + Envoy；建议 RATE_LIMIT_ENABLED=false
.\scripts\drills\resource-leak-observe.ps1 -DurationSec 300 -IntervalSec 25 -Concurrency 50
```

权威示例：`docs/drills/records/resource-leak-observe-20260729-214753.md`（~5min 窗口）。  
多小时 soak 未做前，简历勿写绝对「无持续泄漏」。

---

## 明确未完成（禁止宣称）

- kill-owner RTO：Compose 实测 **4.809s**（`kill-owner-rto-20260813-225823.md`）；勿写成生产 SLA
- 未实测检索 **p95**、生产 **Recall@5**
- **500 并发**仅在 Mock/Compose 短跑有记录时方可引用该次数字（见 `docs/loadtest/results-20260728.md`）；Admin 入口见 `results-20260813.md`
- **无持续泄漏**：仅有约 5 分钟窗口观测（见 `resource-leak-observe-*.md`）；勿写多小时 soak / 绝对永无泄漏
- etcd compaction / PG 不可用（D3/D6）与**正式托管集群** K8s 滚动计时：仍可后续补证据

---

## 演练记录模板

```text
日期：
场景 ID：
环境：Compose / 其他
步骤摘要：
观测（日志/指标/客户端错误）：
是否符合期望：是 / 否
实测数字（仅填写当次测量）：
遗留问题：
```

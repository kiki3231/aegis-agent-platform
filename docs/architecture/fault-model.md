# 故障模型

对照 `docs/drills/fault-drill-checklist.md`。本图回答「坏了会怎样、怎么验证、简历能不能写」。

## 故障域总图

```plantuml
@startuml
skinparam shadowing false
skinparam defaultFontName Microsoft YaHei

rectangle "客户端 / Admin SSE" as Client
rectangle "Envoy + 双 Engine" as Engines
database "Redis\nlease / 限流" as Redis
database "PostgreSQL\n事实源" as PG
database "etcd\n工具目录" as Etcd
queue "Kafka + ingest" as Kafka
cloud "LLM" as LLM

Client --> Engines
Engines --> Redis
Engines --> PG
Engines --> Etcd
Engines --> LLM
Kafka ..> PG : 异步；不在默认 Chat 关键路径

legend left
  | 颜色/标注 | 含义 |
  | <#LightGreen> 已有可复现证据 | 可写简历（须带环境） |
  | <#LightYellow> 组件测 / 半自动 | 可讲设计；克制写成果 |
  | <#Pink> 未闭环 / 禁止宣称 | 勿写成已完成 |
endlegend
@enduml
```

## 场景矩阵（与演练清单对齐）

| ID | 故障 | 期望行为 | 验证层级 | 权威证据 | 简历表述 |
| --- | --- | --- | --- | --- | --- |
| D1 | Redis 中断 | Chat 拒绝；`LEASE_UNAVAILABLE`；**不**无锁跑 ReAct | 自动化契约 + 脚本 | `TestChatContractRedisFailClosed` 等；`scripts/drills/redis-interrupt.ps1` | 可写 fail-closed（有测） |
| D2 | 单 Engine 宕机 | 新请求由存活实例服务；进行中 run 靠租约/恢复接管 | 半自动 | `docs/drills/records/engine-failover-*.md`；RTO 计时见 `kill-owner-rto-*.md` | **可写** Compose+Envoy 下新请求仍通；RTO **只写实测秒数** |
| D3 | etcd watch / compaction | 可再同步；不静默丢工具 | 单测 + 手动观察 | 阶段 3 baseline / watcher 测 | 可讲机制；缺正式演练记录则不夸大 |
| D4 | LLM 429 / 熔断 | 快速失败或熔断打开；不拖垮续约 | 组件单测 | `llm/resilient_test.go` | 可写熔断实现；非压测结论 |
| D5 | Admin↔Engine 抖动 | SSE `Last-Event-ID` 续传；事件可去重 | 契约测 + 手动 | 阶段 2 SSE / gRPC 契约 | 可写续传能力 |
| D6 | PostgreSQL 不可用 | 创建 run / 追加事件失败有明确错误 | 手动（清单仍开放） | — | **勿宣称**已完成正式演练 |
| D7 | 备份恢复 | 逻辑备份可恢复；探针一致 | 半自动 | `docs/drills/records/postgres-backup-restore-20260727-220906.md` | 可写本机 pg_dump/restore PASS |
| K8s | 发布 / 回滚 | RollingUpdate + undo | Kind 实测 | `docs/drills/records/k8s-rollout-20260729-221050.md` | **可写 Kind**；非托管云 SLA |
| 资源 | 短窗口观测 | ~5min 未触发持续增长启发式 | 半自动 | `docs/drills/records/resource-leak-observe-20260729-214753.md` | 须写窗口长度；**勿写**多小时无泄漏 |
| 压测 | 阶梯并发 | Mock 下 error_rate=0 | 短跑 | `docs/loadtest/results-20260728.md`（引擎侧）；`results-20260813.md`（Admin 入口） | 500 档须标注**绕过 Java**；入口容量看 OVERLOADED 拐点 |

## 故障决策简图

```plantuml
@startuml
skinparam shadowing false
start
:组件故障发生;
if (是否 Redis?) then (yes)
  :fail-closed\n拒绝新 Chat;
  stop
elseif (是否单 Engine 进程?) then (yes)
  :Envoy 摘除死节点\n存活实例继续服务;
  note right: 有 Compose 证据\nRTO 见 kill-owner-rto 记录
  stop
elseif (是否工具副作用 UNKNOWN?) then (yes)
  :禁止自动重试\n人工对账;
  stop
elseif (是否 etcd 目录?) then (yes)
  :保留最近有效视图\n或全量再同步\n暂停配置更新;
  stop
elseif (是否 Kafka/ingest?) then (yes)
  :不阻塞核心 Chat\n（设计目标）;
  stop
else (PG / 其它)
  :明确失败；不假装成功;
  note right: D6 正式演练仍开放
  stop
endif
@enduml
```

## 明确禁止写入简历的故障相关主张

1. 把 Compose 实测 kill-owner RTO（`docs/drills/records/kill-owner-rto-20260813-225823.md`，**4.809s**，阈值 30s / PASS）写成**生产 / 托管云 30s RTO SLA**  
2. 生产 **Recall@5≥0.80** / 检索 **p95** 已测  
3. **500 并发**作为生产 / Admin 入口容量（`results-20260728.md` 仅为**绕过 Java 的引擎侧短跑**；真实入口见 `results-20260813.md`，OVERLOADED 拐点=100 / 在途上限 96）  
4. **多小时**无资源泄漏 / soak  
5. **托管云** K8s RTO/RPO SLA  
6. **exactly-once** 端到端语义  

演练和压测入口见 [故障演练](../drills/) 与 [压测指南](../loadtest/)，本轮自动化契约验证的源码和日志路径见 [Admin 与 Console 诊断](../reviews/admin-console-contracts-20261227.md)。

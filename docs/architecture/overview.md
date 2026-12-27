# 系统架构总览

**范围：** Compose / 本机双 Engine + Envoy 拓扑下的逻辑架构。  
部署配置见 [docker-compose.yml](../../deploy/docker-compose.yml)，本轮契约验证见 [诊断和证据](../reviews/admin-console-contracts-20261227.md)。
**不可宣称：** 托管云生产 SLA、exactly-once、未实测的 30s RTO。

## 分层组件图

```plantuml
@startuml
skinparam componentStyle rectangle
skinparam shadowing false
skinparam defaultFontName Microsoft YaHei
skinparam packageStyle rectangle

actor Client as C

package "控制面 (Java)" {
  [agent-admin\nHTTP / JWT / RBAC] as Admin
  [SSE 网关\nLast-Event-ID] as SSE
  [Agent CRUD / 发布冻结] as CRUD
  [OutboxPublisher] as Outbox
}

package "执行面 (Go)" {
  [Engine A] as EA
  [Engine B] as EB
  [Envoy LB\n:50050] as LB
  [自研 ReAct\n步骤机] as ReAct
  [MCP / HTTP / RAG 工具] as Tools
  [delegate_to_*\n单层委派] as Del
}

package "数据与协调" {
  database "PostgreSQL\nruns/events/checkpoints\ntool_invocations\npgvector" as PG
  database "Redis\nlease+fencing\n限流/去重" as Redis
  database "etcd\n工具目录" as Etcd
  queue "Kafka\nRAG 入库任务" as Kafka
}

package "异步入库" {
  [agent-ingest] as Ingest
}

package "观测 (本机 Compose)" {
  [OTel Collector] as OTel
  [Prometheus] as Prom
  [Tempo] as Tempo
  [Grafana] as Graf
}

C --> Admin
Admin --> SSE
Admin --> CRUD
Admin --> Outbox
Admin --> LB : gRPC Chat (stream)
LB --> EA
LB --> EB
EA ..> ReAct
EB ..> ReAct
ReAct --> Tools
ReAct --> Del

Admin --> PG
Admin --> Kafka
Outbox --> Etcd
EA --> PG
EB --> PG
EA --> Redis
EB --> Redis
EA --> Etcd
EB --> Etcd
EA --> OTel
EB --> OTel
Admin --> OTel

Kafka --> Ingest
Ingest --> PG

OTel --> Tempo
EA --> Prom
EB --> Prom
Prom --> Graf
Tempo --> Graf

note right of Redis
  fail-closed：
  不可用则拒绝 Chat
  （LEASE_UNAVAILABLE）
end note

note right of ReAct
  at-least-once 事件
  UNKNOWN 禁盲目重试
  Worker 禁止再委派
end note
@enduml
```

## 职责边界（一句话）

| 组件 | 负责 | 不负责 |
| --- | --- | --- |
| **agent-admin** | 鉴权、Agent 配置发布、SSE 入口、HITL REST、知识库上传、Outbox→etcd | 不跑 ReAct / 不持有 run lease |
| **agent-engine** | run 状态机、lease、检查点、工具/MCP/RAG、委派 | 不对外暴露业务 REST CRUD |
| **PostgreSQL** | 持久化事实源（run / event / checkpoint / 审计 / 向量） | 不承担分布式锁 |
| **Redis** | lease+fencing、限流、幂等去重辅助 | 故障时 **不**降级为无锁执行 |
| **etcd** | 动态工具目录；watch 中断后可全量同步 | 不存 run 事件 |
| **Kafka + ingest** | 知识库异步入库（Compose 服务 `ingest`，`:9093/healthz`） | 故障不得拖垮核心 Chat；PDF/Word 未做 |
| **Envoy** | 双 Engine gRPC LB（本机 Compose） | 默认明文；无 TLS 终结 / CA 轮换 |

Admin 与 Engine 使用共享 PostgreSQL。Engine 写入运行状态、事件、检查点和工具审计，Admin 只读成功运行及其顶层 DONE，用于将最终回答幂等物化到自身的 `messages`。该读取不授予 Admin 运行状态写入职责，所需表权限和升级限制见 [007 迁移说明](../runbooks/message-completions-upgrade.md)。

## 部署视图（本机验证拓扑）

```plantuml
@startuml
skinparam shadowing false

node "Docker Compose 主机" {
  node "engine-a :50051" as A
  node "engine-b :50052" as B
  node "envoy :50050" as E
  database "postgres :5433" as P
  database "redis" as R
  database "etcd" as T
  queue "Kafka" as K
  node "ingest :9093" as I
}

cloud "LLM Provider\n(或 Mock)" as LLM

[Java Admin :8080] as J
[客户端 / 压测] as CL

CL --> J : HTTP + SSE
CL --> E : gRPC (loadtest 可直打 LB)
J --> E
J --> P
J --> R
J --> K
K --> I
I --> P
E --> A
E --> B
A --> P
B --> P
A --> R
B --> R
A --> T
B --> T
A --> LLM
B --> LLM
@enduml
```

权威故障证据：单 Engine stop 后 LB Chat 仍通 → `docs/drills/records/engine-failover-20260728-231852.md`（**勿写未实测 30s RTO**）。

## 视图定位

本文是组件 / 部署视图，与 [`sequences.md`](./sequences.md) 的时序视图和 [`fault-model.md`](./fault-model.md) 的故障视图共用同一套语义约束（at-least-once、Redis fail-closed、UNKNOWN 禁重试、不承诺 exactly-once）。

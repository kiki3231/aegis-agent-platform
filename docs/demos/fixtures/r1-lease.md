# Redis 租约与 fail-closed（R1 入库夹具）

本页供 RAG 端到端演示检索，含稳定关键词 **AEGIS_LEASE_FAIL_CLOSED**。

## 策略

当 Redis 不可用时，平台 **拒绝执行** Chat / 抢租约，而不是降级为无锁裸跑。该语义称为 fail-closed。

标记：AEGIS_LEASE_FAIL_CLOSED。

## 与 exactly-once 的关系

事件与入库均为 **at-least-once**。租约失败不得用「跳过 Redis」来换可用性。

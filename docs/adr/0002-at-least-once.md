# ADR 0002：采用 at-least-once 事件语义

- **状态：** Accepted  
- **日期：** 2026-07-29（阶段 9 文档化；语义贯穿阶段 1–3）  
- **关联：** `request_id` / `event_seq`；工具幂等键；UNKNOWN 禁重试；Redis fail-closed

## Context

分布式执行下，Chat 重试、SSE 重连、实例宕机接管都会导致「同一逻辑动作可能被观察多次」。可选承诺：

| 语义 | 含义 | 在本系统的可行性 |
| --- | --- | --- |
| at-most-once | 可能丢事件 | 与「可恢复 / 可续传」冲突 |
| exactly-once | 端到端恰好一次 | 跨 LLM/工具/网络无法廉价证明 |
| **at-least-once** | 可能重复；靠幂等与去重收敛 | 与检查点重做、事件重放一致 |

副作用工具若在超时后盲目重试，可能造成重复转账类后果。

## Decision

系统对外与对内统一采用 **at-least-once**，并配套收敛机制：

1. **Chat：** 相同 `request_id` 只创建一条 run  
2. **流式事件：** 持久化 `event_seq`；客户端 / 网关按序去重；`Last-Event-ID` 续传  
3. **恢复：** 仅从 LLM/工具前后的安全检查点恢复；允许重做安全点  
4. **只读工具：** 允许受控重试  
5. **副作用工具：** 必须幂等键；结果 **UNKNOWN**（超时/取消且不确定）时 **禁止自动重试**，进入人工对账  
6. **Redis：** 租约与副作用去重路径 **fail-closed**；不可用则拒绝执行，不做无锁降级  
7. **明确不承诺 exactly-once**

## Consequences

### 正面

- 可证明、可测试，避免简历/面试虚假 SLA
- 与 lease 接管、SSE 续传故事一致
- UNKNOWN 规则把「不确定副作用」从自动重试中剥离

### 负面 / 成本

- 客户端与上层必须容忍重复事件并去重
- 人工对账流程需要运维约定（平台提供状态，不自动消解一切）
- 幂等键模板与存储需持续维护

### 验证锚点

- 阶段 1：`request_id` 幂等；阶段 2：SSE 续传 / checkpoint  
- 阶段 3：`tool_invocations`；`ErrUnknownNoRetry`；幂等重放测  
- 演练 D1 Redis fail-closed；故障模型：`docs/architecture/fault-model.md`  
- **禁止**在材料中写 exactly-once

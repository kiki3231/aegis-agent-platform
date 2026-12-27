# 关键时序图

择要覆盖面试高频路径。细节以代码与阶段 baseline 为准。

硬约束提醒：at-least-once；Redis fail-closed；UNKNOWN 禁盲目重试；Worker 禁止再委派。

---

## 1. Chat 主路径（Admin → Engine → 事件流）

```plantuml
@startuml
skinparam shadowing false
actor Client
participant "Admin\nChatBridge" as Admin
database PostgreSQL as PG
participant "Envoy LB" as LB
participant "Engine" as Eng
database Redis

Client -> Admin: POST chat (Agent/session/message)
Admin -> Admin: JWT / RBAC；校验已有会话所有者与 Agent
Admin -> Redis: 获取并续期 session 锁（fail-closed）
Admin -> PG: 会话/消息落库；生成或复用 request_id
Admin --> Client: SSE session（无业务序号）
Admin -> LB: gRPC Chat(request_id, resume_from_seq?)
LB -> Eng: 转发

Eng -> Redis: Acquire run lease + fencing
alt Redis 不可用 / 抢锁失败
  Eng --> Admin: ERROR LEASE_UNAVAILABLE
  Admin --> Client: SSE error（不启动无锁 ReAct）
else 获得租约
  Eng -> PG: 幂等创建/加载 run（同 request_id 不双建）
  Eng -> Eng: 自研 ReAct 步骤机\n(CallLLM / ExecTools / Converge)
  loop 流式事件
    Eng -> PG: append run_events (event_seq++)
    Eng --> Admin: stream event
    Admin --> Client: SSE (id=event_seq)
  end
  Eng -> Redis: Renew / Release lease
end
@enduml
```

要点：

- 相同 `request_id` 只创建一个 run（阶段 1）
- 事件带单调 `event_seq`，客户端可用 `Last-Event-ID` 续传（阶段 2）
- 会话锁覆盖数据库准备和流处理，丢锁时取消上游，完成时回收续期任务
- 只有顶层 DONE 提供主会话最终回答，Worker DONE 不会作为主回答写入历史

---

## 2. Lease + fencing（跨实例互斥）

```plantuml
@startuml
skinparam shadowing false
participant "Engine A" as A
participant "Engine B" as B
database Redis

A -> Redis: SET lease(run) NX + token=1
Redis --> A: OK (owner=A, token=1)
A -> A: 执行 ReAct；定期 Renew

B -> Redis: Acquire 同 run
Redis --> B: ErrNotAcquired

... A 宕机，租约 TTL 到期 ...

B -> Redis: Acquire
Redis --> B: OK (owner=B, token=2 更大)
B -> B: Assert fencing；旧 token 写被拒
note right of B
  接管后从最近安全检查点恢复
  （允许重做安全点 → at-least-once）
end note
@enduml
```

证据：契约测 `TestChatContractRedisFailClosed` / `TestRedisUnavailableFailClosed`；清单 D1。

---

## 3. 检查点恢复 + SSE 续传

```plantuml
@startuml
skinparam shadowing false
actor Client
participant Admin
participant "Engine (新 owner)" as Eng
database PG
database Redis

Client -> Admin: SSE 重连\nHeader Last-Event-ID = N
Admin -> Eng: Chat(resume_from_seq=N)

Eng -> PG: 加载 run + LastEventSeq
alt run 已终态
  Eng --> Admin: 重放 N 之后已持久化事件
else 进行中
  Eng -> Redis: 尝试 Acquire / 接管
  Eng -> PG: LatestCheckpoint\n(pre_llm/post_llm/pre_tool/post_tool)
  Eng --> Admin: 先回放已落库事件 (>N)
  Eng -> Eng: 从检查点继续步骤机
  Eng -> PG: 新事件从 LastEventSeq 续编
  Eng --> Admin: 继续推送
end
Admin --> Client: SSE 续传
Admin -> PG: 只读匹配身份的 SUCCEEDED run 和顶层 DONE
alt 数据库证明成功
  Admin -> PG: 按 run 身份幂等物化最终回答
  Admin --> Client: stream_complete（无 id）
end
@enduml
```

说明：恢复允许在安全点 **重做**；客户端须按 `event_seq` 去重。  
当 N 等于或超过最后一个事件，Engine 可返回空后缀。Admin 只有在共享数据库证明成功并完成历史物化后，才发送无序号完成控制事件。控制台内部消费该事件，没有完成证明的空流仍报告中断。详情见 [Admin 会话约定](../../agent-admin/README.md)。

kill-owner 墙钟（Compose，合成陈旧 run）：`docs/drills/records/kill-owner-rto-20260813-225823.md`（**4.809s** / PASS）。不得写成生产 SLA。

---

## 4. Supervisor 单层委派

```plantuml
@startuml
skinparam shadowing false
participant "Supervisor Runner" as Sup
participant LLM
participant "delegate_to_X 工具" as Del
participant "Worker Runner\n(allowDelegate=false)" as W
participant "Worker LLM" as WL

Sup -> LLM: tools 含 delegate_to_*
LLM --> Sup: tool_call delegate_to_log_analyst
Sup -> Del: 执行委派
Del -> W: 独立上下文（仅 task）\n**不注入** delegate_to_*
W -> WL: 仅 Worker 工具集
WL --> W: 答复 / 工具结果
W --> Del: observation（成功或结构化 error JSON）
Del --> Sup: 工具结果回注
note over W
  Worker 即使定义误带 workers
  也不再委派（单层）
end note
@enduml
```

演示种子与话术：`docs/demos/stage-7-supervisor.md`。

---

## 5. 副作用工具与 UNKNOWN（简图）

```plantuml
@startuml
skinparam shadowing false
start
:PREPARED (写 tool_invocations + 幂等键);
:RUNNING;
if (正常返回?) then (yes)
  :SUCCEEDED;
  stop
elseif (明确失败且可分类?) then (yes)
  :FAILED;
  note right: 同键允许受控重试占用
  stop
else (超时/取消且副作用不确定)
  :UNKNOWN;
  note right: **禁止自动重试**\n人工对账
  stop
endif
@enduml
```

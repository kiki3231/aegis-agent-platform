# Admin 会话访问约定

本轮修复将会话控制权限绑定到持久化的 `sessions.user_id`。

- `DEVELOPER` 可以创建会话、继续自己的会话、确认自己会话中的工具调用，以及取消自己的会话。
- `ADMIN` 可以运维所有已有会话。
- 已有会话必须继续使用其创建时的 `agent_id`，切换 Agent 应创建新会话。
- 会话身份来自经过认证的 JWT subject。请求中的 `userId` 不参与授权或会话归属。
- 对未知会话执行确认或取消返回 HTTP 404，对他人的会话返回 HTTP 403。
- 对话流沿用 SSE 错误事件。越权使用 `FORBIDDEN`，Agent 不一致使用 `REQUEST_CONFLICT`。
- 请求字段、响应成功字段和 gRPC 消息保持兼容。

历史会话的所有者数据保持原样。旧数据中属于 `anonymous` 的会话可由 `ADMIN` 运维，本轮不会自动改写所有者。

会话锁从拿到锁开始续期，覆盖数据库准备和引擎流处理。续期使用 token 条件更新。锁丢失或 Redis 续期失败会取消上游流并停止续期，定时器在正常完成、失败、超时和断连时回收。

## 验证

运行 `mvn --batch-mode --no-transfer-progress verify` 执行单元测试和真实 Spring 权限链测试。

`SessionControlAuthorizationTest` 使用 JWT 过滤器区分会话所有者、其他开发者和管理员，断言拒绝时没有 gRPC 调用。`ChatSessionAuthorizationTest` 在 HTTP 线程清理安全上下文后运行准备任务，验证身份与管理员权限能够跨异步边界保留。

`AgentServicePostgresIT` 需要显式指定一次性 PostgreSQL 地址，通过 `postgres-it` profile 运行。测试创建唯一 schema，使用真实 JPA 事务并发创建版本和发布，结束时删除自身 schema。

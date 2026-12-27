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

Redis 读超时由显式 `spring.data.redis.timeout` 控制，建连超时由显式 `spring.data.redis.connect-timeout` 控制，两项独立生效。未配置时保留原客户端默认值，命令等待为 60 秒，建连为 10 秒。本轮未设置新的生产超时要求。Redis 不可用时拒绝无锁执行，错误返回所需时间受这些配置和具体连接状态影响。

## 验证

Admin 使用 Java 17 与 Spring Boot 4.2.1，公开 HTTP JSON 暂由 Jackson 2 兼容模块处理。依赖安全检查、升级范围和唯一适用性例外见 [运行依赖安全审查](../docs/reviews/admin-runtime-dependencies-20261227.md)。协议字段和数据库结构保持本轮既有约定。

运行 `mvn --batch-mode --no-transfer-progress verify` 执行单元测试和真实 Spring 权限链测试。

`SessionControlAuthorizationTest` 使用 JWT 过滤器区分会话所有者、其他开发者和管理员，断言拒绝时没有 gRPC 调用。`ChatSessionAuthorizationTest` 在 HTTP 线程清理安全上下文后运行准备任务，验证身份与管理员权限能够跨异步边界保留。

`AgentServicePostgresIT` 需要显式指定一次性 PostgreSQL 地址，通过 `postgres-it` profile 运行。测试创建唯一 schema，使用真实 JPA 事务并发创建版本和发布，结束时删除自身 schema。

## 恢复回答与历史记录

普通完成、首次恢复和重复恢复统一通过数据库幂等写入最终回答。共享 PostgreSQL 中已成功的运行按 `request_id`、已授权的 `session_id` 和 `agent_id` 查询同一运行的顶层 `done` 事件，使用其权威 `run_id` 生成完成键。即使续传位置等于或超过最后一个事件，完成回调仍可以补齐历史记录。传输故障后也会尝试读取已经提交的成功终态，不会把失败或运行中的记录当作成功回答。

Engine 继续独占运行状态机、事件和检查点写入。Admin 的数据库账号需要读取同一运行库的 `agent_runs` 与 `run_events`，并写入自身的 `messages`，不会更新运行状态或接管 run lease。没有共享持久化运行记录的开发模式无法证明终态空续传已完成，因此这种空流仍会被控制台报告为中断。

`messages.completion_key` 是可空的内部字段。相同会话与完成键由数据库唯一索引保护，写入采用 `INSERT ... ON CONFLICT DO NOTHING`。不同请求得到相同文本时会保留各自的回答。在不持久化运行记录的开发模式中，已收到的答案使用请求标识作为完成键。

已有数据库升级需要先排空旧 Admin 实例，依次执行 `data/migrations/007_message_completions.sql`、`008_tool_event_materialization.sql` 和 `009_user_request_identity.sql`，随后启动新实例。三份初始化脚本已同步新字段与索引。迁移可以重复执行，并按无歧义的会话与原始 trace 关联回填一条已有最终回答，保留历史行及已有重复数据。旧恢复路径生成的随机 trace 无法可靠关联原运行，这类历史行保持空完成键。旧 Admin 实例继续写入空身份键时无法获得新索引的去重保护，因此本次升级不支持以混跑旧实例的方式获得完整幂等保证。

升级步骤和回退边界见 [迁移说明](../docs/runbooks/message-completions-upgrade.md)。工具事件复用内部完成键，按 `event:<run_id>:<event_seq>` 原子去重，普通流与恢复流统一写入。权威成功运行物化最终回答前，会按序补齐全部顶层工具调用和结果，防止下一轮历史出现缺失结果的工具调用。历史构建按原始问题的 trace 或已物化运行的最早记录定位轮次，再按事件序号排列，迟到补偿不会排到最终答案之后。

旧库在 007 后还需执行 `008_tool_event_materialization.sql`，按相同会话、原始 trace、事件类型和 call ID 回填无歧义的旧工具事件。原始行、已有重复和无法关联的旧 trace 均保留。旧用户消息没有 trace 且整轮从未保存任何输出时，无法可靠推断该运行属于哪条旧问题，迁移不会猜测或改写归属。

009 新增可空 `messages.request_key VARCHAR(128)` 及仅覆盖用户消息的全局部分唯一索引，与 Engine 全局 `request_id` 对齐。会话授权和 Agent 绑定先行，同一请求的首次用户原文与 trace 原子保留，cutoff 为 0 或正数的重试均复用，不会再次追加用户轮次。已存在旧运行时沿用其原文和 trace，不猜测或改写未知旧用户行。迁移仅为 session 和 trace 无歧义对应的旧用户行回填 request_key，重复与未知行保持原样。

显式 runId 已存在且 request_id 尚未绑定运行时，在写用户消息前返回 `REQUEST_CONFLICT`。同 request_id 已有合法运行时继续按 request_id 的 first-wins 语义处理，保留转发的 runId 字段，由 Engine 使用该 request_id 的权威运行，不因传入另一个 runId 追加用户行或替换原文。

`ChatRequestIdentityPostgresIT` 验证首帧丢失后的零序号重试、失败后重试、六路无运行首入、跨会话竞争与跨 Agent 拒绝、相同文本不同请求、128 字符请求键、后续 history，以及 007–009 旧表迁移重复执行。未携带 session 的首次请求重试无法推断原会话，服务端不会凭 request_id 跨会话恢复。

`ChatTranscriptPostgresIT` 在独立 schema 中验证首次恢复、重复请求、六路并发恢复、相同文本的不同请求、续传位置等于或超过 DONE、DONE 后断连、传输错误补齐、成功状态与身份约束，以及 007/008 迁移重复执行。工具历史测试同时验证原 call 配对恢复 result、多轮顺序、同 call ID 跨 run、Worker 排除和全量漏收后的轮次定位。

当共享数据库证明运行已经成功完成，且最终回答已写入或已有记录时，Admin 可以发送无 `id` 的 `stream_complete` SSE 传输控制事件。控制台内部消费该事件，保留业务事件序号与 Engine 严格大于续传位置的规则。没有完成证据的空流仍会报中断，不会用这个标记掩盖非终态断流。

## 文档上传失败重试

Kafka 投递失败时仍返回 HTTP 503，已创建的文档保持 `pending`。响应额外包含 `X-Document-Id` 和 `X-Document-External-Id`，后者使用 UTF-8 表单 URL 编码，能够安全携带空格、加号及非 ASCII 标识。调用方解码后应使用同一个 `externalId` 重试。

控制台在发送上传请求前生成文档外部标识，兼容调用方已经指定的标识。无论收到 503 还是在响应前断网，错误对象都会保留本次标识，上传表单会回填该值。再次提交可以复用同一条待入库文档。

相同知识库与外部标识通过 PostgreSQL 原子 upsert 写入文档，复用原有 ID 和创建时间，将元数据与状态更新为本次上传的 `pending`。写入事务在调用消息发布器之前提交，发布失败不会回滚待重试文档。该实现使用 `004_rag_ingest_inbox.sql` 已建立的部分唯一索引，无需新增表结构。

`KnowledgeIngestPostgresIT` 使用独立 schema 和真实 JPA 事务验证六路首次上传、重复上传、发布失败后的可见性与重试。实际 Hibernate 统计显示，每次上传的 JPA SQL 从三条减少到两条，包括知识库查询和原子文档写入。该计数不包含消息发布器内部的数据库操作。

# 会话消息幂等迁移

## 适用范围

已有数据库升级到使用消息身份键的 Admin。全新空库由 [data/init-core.sql](../../data/init-core.sql)、[data/init.sql](../../data/init.sql) 或 [deploy/init.sql](../../deploy/init.sql) 初始化，已有数据卷需要依次执行 [007_message_completions.sql](../../data/migrations/007_message_completions.sql)、[008_tool_event_materialization.sql](../../data/migrations/008_tool_event_materialization.sql) 和 [009_user_request_identity.sql](../../data/migrations/009_user_request_identity.sql)。008 仅回填已有工具事件身份，009 新增可空 request_key 列和用户请求部分唯一索引。重启 Compose 不会重新执行已有数据卷的初始化脚本。

本说明只描述升级过程，本轮没有操作生产数据库或执行生产部署。

## 部署前提

- 先前迁移已经完成，`sessions`、`messages`、`agent_runs` 和 `run_events` 存在且相互匹配
- Admin 与 Engine 连接同一运行库和 schema
- Engine 保持运行状态、事件和检查点的写入职责
- Admin 账号可读取 `agent_runs` 与 `run_events`，并写入 `messages`
- 数据库变更账号可在 `messages` 增加字段、回填数据并创建索引

Admin 先授权 session 并验证 Agent，再只读检查 request 已绑定的会话与 Agent。完成补齐只接受 `SUCCEEDED` 及同一运行的顶层 `done`。它不会更新运行状态或接管 Engine 租约。

## 升级顺序

1. 按 [备份恢复说明](postgres-backup-restore.md) 备份，并在隔离环境验证可恢复性
2. 停止向旧 Admin 分配新请求，等待活跃请求结束并排空全部旧实例，保留数据库和消息数据
3. 在目标库依次执行 007、008 和 009，确认字段、部分唯一索引和可映射的旧消息身份
4. 启动新版 Admin，确认用户消息写入 request_key，完成回答和工具事件写入 completion_key，零序号重试与重复恢复不会重复追加
5. 验证最后一个事件之后的空续传只在有权威成功证据时正常完成，非终态断流仍可见

迁移可重复执行，但仍应按既有变更流程在隔离副本上预演。仅修改 `CREATE TABLE IF NOT EXISTS` 或重新启动应用无法给已有表补充字段。无需为此删除数据卷。

## 数据兼容边界

`completion_key` 可空，唯一约束覆盖同一 session 的非空完成键。新版使用权威 run 身份，原子写入采用 `ON CONFLICT DO NOTHING`，不同请求得到相同文本会分别保存。

`request_key` 独立可空，长度为 128 字符，只为用户消息建立全局部分唯一索引。普通提交和续传统一按 request_id 原子保留首次原文与 trace，避免依赖传输 cutoff 判断新用户轮次。跨会话或跨 Agent 的已绑定请求被拒绝，拒绝时不写入用户消息。没有旧运行时由该索引处理并发首入，已有运行时使用权威 user_message 与 trace，不再追加未知旧用户行。009 仅回填 session 和原始 trace 两侧均无歧义的旧用户记录，保留旧重复、未知 trace 和无 trace 的行，不按文本去重。

请求身份查询在会话授权之后执行。新 request_id 指向已存在的显式 runId 时拒绝写入用户消息，错误不包含原运行详情。同 request_id 已有合法运行时，保持 Engine 按 request_id 返回原运行的 first-wins 语义，显式 runId 字段继续原样转发，输入沿用权威原文与 trace。

定位已有请求的重试需要原 session 和 request_id。首次请求未携带 session 且会话响应完全丢失时，重试无法无歧义推断原会话，服务端不会凭 request_id 将新请求迁入另一个会话。

工具事件键为 `event:<run_id>:<event_seq>`，普通流和恢复流共享幂等写入。在最终回答物化前，Admin 从同一权威成功运行按序补齐顶层工具事件。历史构建使用原问题 trace 或已有运行记录的最早位置作为轮次锚点，并按 event_seq 恢复工具顺序。新版用户消息保存原始 trace，补偿消息使用运行原始 trace。

迁移按相同 session 和原始 trace 关联唯一成功运行，回填一条无歧义的已有最终回答。历史行和已有重复内容会保留。旧恢复路径生成的随机 trace 无法可靠映射原运行，这类历史行保持空完成键。

008 按 session、原始 trace、事件类型和 call ID 精确匹配单个持久化工具事件，只给一条无歧义历史行回填事件键。重复和不明确的行保留，不按文本内容去重。旧用户消息未保存 trace 且整轮没有任何已物化输出时，无法无歧义定位原问题，迁移不会推断其归属。

旧 Admin 仍会写入空身份键，无法受到新部分唯一索引的完整保护。因此升级需要排空旧实例，不能以新旧混跑的方式获得完整幂等保证。

不持久化运行记录的开发模式可以对已收到的答案和带序号工具事件按 request 身份去重。没有共享运行记录时，终态空后缀仍缺少完成证明，也无法补齐未收到的权威工具事件。

## 回退和验证

新增 completion_key 和 request_key 均为可空字段，旧应用通常可以忽略它们。需要回退时先排空新版 Admin，再使用经过验证的旧版本，保留新增列、索引和已有消息。旧版本恢复原有写入行为，也会失去本轮新增的用户请求幂等和首次恢复补齐保证。不要通过删列或清空消息来回退。

[ChatTranscriptPostgresIT](../../agent-admin/src/test/java/com/agentplatform/admin/service/ChatTranscriptPostgresIT.java) 在独立 PostgreSQL schema 验证旧表迁移重复执行、保留旧行、回填、首次恢复、重复恢复、并发恢复，以及 cutoff 等于或大于 DONE 的边界。测试需要显式指定一次性数据库地址，运行方法见 [Admin 验证说明](../../agent-admin/README.md#验证)。

[ChatRequestIdentityPostgresIT](../../agent-admin/src/test/java/com/agentplatform/admin/service/ChatRequestIdentityPostgresIT.java) 验证 cutoff 为零时的首帧丢失、运行失败后重试、无运行六路首入、全局请求跨会话竞争、跨 Agent 拒绝、原文和 trace 保持、128 字符键与 007–009 连续重复升级。

同一测试还实际执行三份初始化脚本的消息表与索引 DDL，确认全新 schema 的全局请求约束一致。

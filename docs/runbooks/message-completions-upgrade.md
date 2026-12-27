# 会话最终回答幂等迁移

## 适用范围

已有数据库升级到使用 `messages.completion_key` 的 Admin。全新空库由 [data/init-core.sql](../../data/init-core.sql)、[data/init.sql](../../data/init.sql) 或 [deploy/init.sql](../../deploy/init.sql) 初始化，已有数据卷需要单独执行 [007_message_completions.sql](../../data/migrations/007_message_completions.sql)。重启 Compose 不会重新执行已有数据卷的初始化脚本。

本说明只描述升级过程，本轮没有操作生产数据库或执行生产部署。

## 部署前提

- 先前迁移已经完成，`sessions`、`messages`、`agent_runs` 和 `run_events` 存在且相互匹配
- Admin 与 Engine 连接同一运行库和 schema
- Engine 保持运行状态、事件和检查点的写入职责
- Admin 账号可读取 `agent_runs` 与 `run_events`，并写入 `messages`
- 数据库变更账号可在 `messages` 增加字段、回填数据并创建索引

Admin 的补齐查询同时绑定 request、已授权 session 和 Agent，只接受 `SUCCEEDED` 及同一运行的顶层 `done`。它不会更新运行状态或接管 Engine 租约。

## 升级顺序

1. 按 [备份恢复说明](postgres-backup-restore.md) 备份，并在隔离环境验证可恢复性
2. 停止向旧 Admin 分配新请求，等待活跃请求结束并排空全部旧实例，保留数据库和消息数据
3. 在目标库执行 `data/migrations/007_message_completions.sql`，确认字段与部分唯一索引已创建
4. 启动新版 Admin，确认新完成回答写入 completion_key，首次恢复和重复恢复不会重复追加
5. 验证最后一个事件之后的空续传只在有权威成功证据时正常完成，非终态断流仍可见

迁移可重复执行，但仍应按既有变更流程在隔离副本上预演。仅修改 `CREATE TABLE IF NOT EXISTS` 或重新启动应用无法给已有表补充字段。无需为此删除数据卷。

## 数据兼容边界

`completion_key` 可空，唯一约束覆盖同一 session 的非空完成键。新版使用权威 run 身份，原子写入采用 `ON CONFLICT DO NOTHING`，不同请求得到相同文本会分别保存。

迁移按相同 session 和原始 trace 关联唯一成功运行，回填一条无歧义的已有最终回答。历史行和已有重复内容会保留。旧恢复路径生成的随机 trace 无法可靠映射原运行，这类历史行保持空完成键。

旧 Admin 仍会写入空完成键，无法受到新部分唯一索引的完整保护。因此升级需要排空旧实例，不能以新旧混跑的方式获得完整幂等保证。

不持久化运行记录的开发模式只能对已收到的答案按 request 身份去重。没有共享运行记录时，终态空后缀仍缺少完成证明。恢复前遗漏的工具调用中间历史也不会由本迁移自动补齐。

## 回退和验证

新增字段为可空字段，旧应用通常可以忽略它。需要回退时先排空新版 Admin，再使用经过验证的旧版本，保留新增列、索引和已有消息。旧版本恢复原有写入行为，也会失去本轮新增的幂等和首次恢复补齐保证。不要通过删列或清空消息来回退。

[ChatTranscriptPostgresIT](../../agent-admin/src/test/java/com/agentplatform/admin/service/ChatTranscriptPostgresIT.java) 在独立 PostgreSQL schema 验证旧表迁移重复执行、保留旧行、回填、首次恢复、重复恢复、并发恢复，以及 cutoff 等于或大于 DONE 的边界。测试需要显式指定一次性数据库地址，运行方法见 [Admin 验证说明](../../agent-admin/README.md#验证)。

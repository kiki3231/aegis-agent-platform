# Admin 与 Console 契约诊断

本轮检查覆盖 Admin 全部五个业务 Controller、对应服务和持久化边界，以及 Console 页面与 API 的交互。`a8e6732` 完成首轮冻结，随后独立验收确认既有恢复工具历史缺失，本轮补齐后重新验收。本文记录可纳入 PR 的模块影响和验证范围。

## 模块与影响

| 模块 | 已确认的问题和修复 | 主要验证 |
| --- | --- | --- |
| 会话权限 | 捕获真实认证身份，DEVELOPER 只控制本人会话，ADMIN 保留运维权限，已有会话固定 Agent | [会话权限测试](../../agent-admin/src/test/java/com/agentplatform/admin/security/SessionControlAuthorizationTest.java)、[异步会话授权](../../agent-admin/src/test/java/com/agentplatform/admin/service/ChatSessionAuthorizationTest.java) |
| 会话生命周期 | session 元数据提前发送，锁覆盖准备和流处理并续期，取消和收尾回收资源，执行器拒绝时仍完成收尾 | [生命周期测试](../../agent-admin/src/test/java/com/agentplatform/admin/service/ChatBridgeLifecycleTest.java)、[租约测试](../../agent-admin/src/test/java/com/agentplatform/admin/service/ChatSessionLeaseTest.java) |
| 用户请求身份 | 可空 request_key 独立全局预留，零序号和正序号重试沿用首次原文与 trace，拒绝跨会话及跨 Agent 绑定 | [真实 PG 请求身份测试](../../agent-admin/src/test/java/com/agentplatform/admin/service/ChatRequestIdentityPostgresIT.java) |
| SSE 和最终回答 | 按完整帧解析，保留序号和多行数据，拒绝无完成证明的 EOF，仅顶层 DONE 提供最终回答，按权威 run 幂等补齐恢复回答和工具历史 | [Console 行为测试](../../agent-console/test/api.test.mjs)、[真实 gRPC 终态测试](../../agent-admin/src/test/java/com/agentplatform/admin/service/chat/ChatGrpcClientTerminalTest.java)、[真实 PG transcript 测试](../../agent-admin/src/test/java/com/agentplatform/admin/service/ChatTranscriptPostgresIT.java) |
| Agent 版本 | 锁定同一父 Agent 行，串行化版本分配和发布，保留现有版本与发布接口 | [真实 PG 并发测试](../../agent-admin/src/test/java/com/agentplatform/admin/service/AgentServicePostgresIT.java) |
| Tool 与 MCP | schema 发送为对象，统一 MCP 规范名查找，验证合并后密钥引用，按存储和执行契约校验参数 | [注册参数测试](../../agent-admin/src/test/java/com/agentplatform/admin/service/RegistrationValidationTest.java)、[MCP 测试](../../agent-admin/src/test/java/com/agentplatform/admin/service/McpServerServiceTest.java) |
| KB 上传 | 同文档使用稳定分区键，原子 upsert 复用 ID 和创建时间，发布前提交 pending，失败响应与表单保留重试标识 | [上传测试](../../agent-admin/src/test/java/com/agentplatform/admin/service/kb/KnowledgeIngestServiceTest.java)、[真实 PG 上传测试](../../agent-admin/src/test/java/com/agentplatform/admin/service/kb/KnowledgeIngestPostgresIT.java) |
| Console 认证与产物 | 校验缓存结构，避免角色渲染异常，同步源代码和静态构建产物 | [Console 行为测试](../../agent-console/test/api.test.mjs)、TypeScript 与 Vite 构建 |

Worker 快照冻结、历史构建、JWT、角色矩阵和 SecretRefs 也已检查并通过现有回归。Admin 没有 Eval、Trace 查询或 Session list/history REST 模块。Outbox、Engine、Ingest、真实浏览器流程、远程 CI 和最终交付由全项目验收统一覆盖，本文不替代这些结果。

## 架构与兼容

HTTP 请求字段、成功响应字段和 gRPC 协议保持兼容。Admin 继续承担入口、授权和 transcript，Engine 继续独占运行状态机和事件写入。Admin 新增对共享 PG 成功运行、顶层 DONE 和工具事件的只读查询，最终回答和工具历史以内部完成键幂等写入。

有意收紧会话权限，历史 anonymous 会话只允许 ADMIN 运维，所有者数据保持原样。恢复链路新增无序号 `stream_complete` 控制事件，只有权威成功证明和历史物化后才发送，Console 内部消费，不改变 Engine 的事件序号。

已有库需要依次执行 [007–009 迁移](../runbooks/message-completions-upgrade.md)，先排空旧 Admin。009 新增可空 request_key 与独立用户请求唯一索引，避免与已有完成键索引产生双重唯一冲突。工具事件按 run 与 event_seq 幂等写入，成功运行物化最终回答前补齐全部顶层工具事件。历史随机恢复 trace 无法可靠回填，旧实例写 NULL 也无法受到新索引完整保护。旧问题没有 trace 且整轮没有任何已物化输出时，无法可靠推断旧问题归属。已有旧运行时使用其原始 user_message 和 trace，跳过新增用户行，保留旧未知记录。没有共享运行记录的 MemoryStore 开发模式无法证明终态空后缀已完成，也不能补齐未收到的工具事件。

执行器饱和时收尾可能在 gRPC 回调线程执行，用于保证资源释放，也会占用该回调线程。现有有界线程池和并发许可保持不变。

## 验证与测量

冻结提交执行 Java 全量 `*Test,*PostgresIT` 的 `verify`，152 个测试通过，零失败、零错误、零跳过。其中 17 个真实 PostgreSQL 测试覆盖 Agent 2 个、transcript 11 个、KB 4 个，另有 3 个实际 loopback gRPC 测试。数据库测试只使用显式指定的一次性数据库和唯一 schema。

恢复工具历史修复合并全项目已交付的调度与 HTTP 错误处理后，重新执行同一全量命令，176 个测试通过，零失败、零错误、零跳过。其中 28 个真实 PostgreSQL 测试覆盖 Agent 2 个、transcript 21 个、KB 4 个、Outbox 1 个。新增验证涵盖部分和完全漏收、迟到补偿顺序、六路并发、跨 run 相同 call ID、Worker 排除、损坏事件拒绝，以及 008 重复执行时保留重复和无法关联的旧行。

零序号用户消息重复在原基线和本轮候选均有同样五个真实 PG 红例，属于既有缺陷。请求身份测试覆盖无运行、运行中、成功、失败、跨会话竞争、跨 Agent、首次原文与 trace、128 字符键、后续 history、无 session 重试边界、空旧 trace、007–009 旧表升级和三份初始化脚本。显式 runId 指向另一 request 的红例确认拒绝前曾留下用户行，现于授权后提前检查；同 request_id 的权威运行仍遵循既有 first-wins 语义。首次复用 completion_key 的实验触发 PostgreSQL 双唯一索引并发冲突，最终采用独立 request_key；失败证据保留，未通过忽略异常取得成功。

请求身份修复阶段的全量验证 197 项通过，零失败、零错误、零跳过，其中真实 PostgreSQL 49 项，包括新增请求身份 21 项。Console 14 项行为测试复验通过。请求预留增加一次已有运行身份读取，无既有运行时执行原子用户预留，未宣称该路径延迟或吞吐改善。

后续运行栈升级保留上述断言，并补充真实 HTTP 旧 JSON 契约和普通 JWE 拒绝测试，Java 阶段结果增至 199 项。全项目另有 Vite 三种换行产物一致性测试，Console 合计 15 项。最终集成 SHA、独立验收和完整旅程以[交付证据](delivery-20261227.md)为准。

Console 14 个 Node 行为测试通过，TypeScript 静态检查和 Vite 生产构建通过。静态 JS 哈希保持 `index-BtTnOWXk`，构建后工作树干净。当前修改与基线至冻结提交的 `git diff --check` 均通过。

工具历史补偿增加一次授权运行事件读取，并对每个顶层工具事件执行原子去重写入。它修复已证实的历史缺失和乱序，尚未测量该补偿路径的端到端延迟或吞吐。

KB 六路同文档首传基线为一次成功和五次唯一键错误，修复后全部成功且只保留同一文档。Hibernate 实际统计每次上传 JPA SQL 从三条降为两条，包括知识库查询和文档写入，不含消息发布器内部数据库操作。没有据此宣称端到端延迟或吞吐收益。

红绿日志是本轮生成的本地验收产物，不属于仓库源码。统一归档时保留以下仓库相对路径，运行凭证通过环境注入，不应复制进 PR。

- `artifacts/console-admin/decisions.tsv` 记录关键决策
- `artifacts/console-admin/full-verify-final.txt` 记录冻结提交 Java 全量验证
- `artifacts/console-admin/console-final-test.txt` 和 `console-final-build.txt` 记录 Console 验证
- `artifacts/console-admin/transcript-red.txt` 和 `transcript-green.txt` 记录恢复历史反例
- `artifacts/console-admin/worker-done-red.txt` 和 `worker-done-green.txt` 记录子 Agent 完成边界
- `artifacts/console-admin/kb-concurrency-red.txt` 和 `kb-concurrency-green.txt` 记录并发与 SQL 基线
- `artifacts/console-admin/tool-history-independent-red.txt` 和 `tool-history-postgres-red.txt` 记录独立工具历史反例
- `artifacts/console-admin/tool-history-turn-order-red.txt` 记录全量漏收后迟到补偿的轮次反例
- `artifacts/console-admin/tool-history-expanded-green.txt` 和 `tool-history-full-green.txt` 记录工具历史修复回归
- `artifacts/console-admin/tool-history-final-verify.txt` 记录包含旧重复行保留反例的最终 176 项验证
- `artifacts/console-admin/tool-history-console-test.txt`、`tool-history-console-build.txt` 和 `tool-history-doc-links.txt` 记录本批 Console 与文档复验
- `artifacts/console-admin/request-identity-head-final-red.txt`、`request-identity-base-final-red.txt` 和 `request-identity-expanded-red.txt` 记录零序号请求反例及归因
- `artifacts/console-admin/request-identity-initial-green.txt` 保留首次实现的双唯一索引失败证据
- `artifacts/console-admin/request-identity-expanded-green.txt`、`request-identity-full-verify.txt` 和 `request-identity-concurrency-repeat.txt` 记录独立请求键回归
- `artifacts/console-admin/request-identity-run-conflict-red.txt` 记录显式 runId 复用导致用户垃圾行的红例
- `artifacts/console-admin/request-identity-release-verify.txt` 记录该批最终全量回归
- `artifacts/console-admin/request-identity-profile-verify.txt` 记录仓库正式 postgres-it profile 验证
- 各独立批次的其他 red/green 日志与 `handoff.md` 保存在同目录

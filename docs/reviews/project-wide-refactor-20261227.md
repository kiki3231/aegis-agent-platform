# 2026-12-27 全项目诊断与重构报告

## 目标与审查范围

本轮从 `ce0ccc63175a38f3774657171dbf3a26be5b334f` 开始，预算六小时。保持现有业务语义、HTTP/gRPC 消息字段及既有数据，按可复现缺陷优先实施。采用用户指定的 [pstack-zh](https://github.com/Kiasma1/pstack-zh) 工作流，包括 how、why、architect、arena、swarm、TDD、反例审查和独立验收。该仓库是 Lauren Tan 来源 pstack 的中文适配，本轮没有修改全局技能或声称启用项目中不存在的运行时开关。

独立 worker 分工覆盖 Engine、Admin/Console、Ingest/交付，root 负责执行权、持久化、集成、安全分派和最终交付。两个独立设计上下文比较 checkpoint 所有权方案，另一个未参与生产实现的上下文承担最终验收。各上下文使用相同基础模型，独立验收不代表跨模型或第三方认证。

| 主要范围 | 审查内容 | 验证锚点 |
| --- | --- | --- |
| Admin HTTP 与安全 | JWT/RBAC、身份传递、真实 Servlet 分派、参数边界 | SecurityHttpErrorTest、SessionControlAuthorizationTest、真实 HTTP driver |
| Admin 业务与存储 | Agent 版本、会话租约、请求与历史幂等、KB、Outbox、etcd | AgentServicePostgresIT、ChatTranscriptPostgresIT、KnowledgeIngestPostgresIT、EtcdTransportCompatibilityTest |
| Console | 认证缓存、全部业务页面、SSE 帧、工具 JSON、上传重试、静态产物 | Node 行为测试、TypeScript、Vite、浏览器实际操作 |
| Engine 执行 | ReAct、预算、上下文压缩、HITL、单层委派、取消 | planner、agent、tool 的未缓存 race 测试 |
| Engine 持久化与恢复 | 请求快照、初始输入、owner、事件、checkpoint、扫描接管 | runstore 真 PG 并发、server 契约、独立排队接管反例、双 Engine 故障转移 |
| 工具、MCP 与检索 | 审计 UNKNOWN、执行权检查、SSRF、目录热接入、embedding 维度 | executor、MCP/HTTP 原有安全回归、真实 stdio echo、RAG 真 PG |
| Ingest | Kafka 消费顺序、冷 topic、扩容、文档代际、事务与批量写入 | 真 Kafka offset、store 真 PG、进程退出测试、完整入库流程 |
| 协议与配置 | 提交的双语言生成物、默认模型、显式 embedding 模式、Compose 凭据 | Proto Drift、配置测试、生成物差异、Compose config |
| 部署与演练 | Compose、Kubernetes 资源和脚本、备份恢复、故障退出与恢复 | PowerShell 正负路径、一次性库备份恢复、隔离栈清理合同 |
| 观测与工程 | readyz、metrics、日志证据、统一验证、CI 下载失败 | drills、统一入口、远程 CI 与依赖公告检查 |

Kubernetes 清单和观测接线进行了代码与脚本检查，没有执行生产部署、真实集群滚动升级或云环境容量认证。已有用户容器、卷和数据库不属于本轮操作范围。

## 原始基线与根因

原始 Go 单元与未缓存 race、Java 37 个测试、Console 类型检查与生产构建、Compose 配置均通过。基线通过仍遗漏真实数据库并发、完整流结束、首次响应丢失、Servlet 二次分派和空 Kafka topic 等边界。

主要问题集中在跨边界契约。Redis 租约断言与数据库写入之间存在竞争窗口，重复投递和网络恢复路径缺乏一致的持久身份，依赖和验收脚本又可能把真实失败呈现为通过或错误状态。优化优先建立数据库约束和单一事实源，再减少确定可测的数据库往返。

## 已确认问题与优先级

P1 表示可能导致重复执行、数据丢失、越权、错误成功或核心流程不可用。P2 表示吞吐、工程验证或可维护性缺陷。P3 表示文档和维护约束。本表将同一根因的多个表现归为一项，避免用测试数量代替问题数量。

| 编号 | 优先级 | 已确认根因 | 实际处理和回归 |
| --- | --- | --- | --- |
| R01 | P1 | 旧 owner 在新租约后仍可写 checkpoint 或状态 | 显式 PG claim、精确 token、共同行锁，真 PG 排队接管和旧写拒绝 |
| R02 | P1 | checkpoint 的 MAX+1 分配发生并发冲突 | 同事务锁定父 run，24 路并发序号唯一 |
| R03 | P1 | 事件重复或乱序改变状态投影 | 仅新增有效 seq 投影，终态保持，Memory/PG 合同一致 |
| R04 | P1 | MemoryStore 引用暴露和 ID 冲突破坏其他请求 | 入出边界 clone、批次身份校验、冲突不覆盖 |
| R05 | P1 | 已配置 PG 故障后静默改用内存 | 启动失败并非零退出，真实子进程覆盖 |
| R06 | P1 | 同 request 重试采用新的定义、模型或消息 | 绑定 session/Agent，沿用持久快照，竞态赢家校验 |
| R07 | P1 | 首次 claim 前中断丢失冻结历史 | run 和初始 pre_llm checkpoint 原子创建 |
| R08 | P1 | 冻结模型和空默认模型绕过模型配额 | 准入与执行共用有效模型，新 run 冻结根默认模型 |
| R09 | P1 | checkpoint 读取错误或有效空 JSON 导致从头执行 | 读错 fail-closed、状态形状检查，反例验证零 LLM 调用 |
| R10 | P1 | 子 Agent 和确认后工具缺少执行权边界校验 | 继承 guard，LLM、工具入口和确认后执行前检查 |
| R11 | P1 | 恢复缓冲与序号并发读写 | 同 mutex 协调，64 工具和 130 事件 race 验证 |
| R12 | P1 | 上下文压缩切断 assistant/tool 交换 | 保留完整工具交换，历史构建回归 |
| R13 | P1 | 取消导致工具终态审计未写入或错误被吞 | 有界脱离取消写 UNKNOWN，审计失败不伪装成功 |
| R14 | P1 | 同步事件错误后仍执行副作用 | 错误传播并在执行前停止 |
| R15 | P1 | 提前确认丢失、旧 session 完成误删新注册 | 发布前注册确认、按注册身份清理 |
| R16 | P1 | 收敛调用漏计预算、截断 LLM 流被当成功 | 共享预算计费，完成帧和 API 错误检查 |
| R17 | P1 | session 元数据过晚、身份或锁生命周期错误 | 元数据先发、认证快照、租约覆盖准备至收尾、拒绝执行器时清理 |
| R18 | P1 | 会话缺少所有者和 Agent 一致性约束 | DEVELOPER 仅本人，ADMIN 运维，固定 Agent，忽略伪造 userId |
| R19 | P1 | HTTP ERROR/ASYNC 再鉴权改写原业务响应 | 仅容器内部二次分派放行，匿名入口和直接 /error 仍拒绝 |
| R20 | P1 | SSE 在 data 行立即派发、序号和 EOF 处理不完整 | 完整帧派发、多行、跨 chunk CRLF、完成证明 |
| R21 | P1 | 恢复成功回答缺失或重复，终态空后缀误报错误 | 权威 run/DONE 证明、完成键幂等、无序号 stream_complete |
| R22 | P1 | 恢复漏收工具结果，迟到物化导致历史错序 | run/event_seq 幂等补齐、原轮次排序、008 无歧义回填 |
| R23 | P1 | cutoff=0 重试重复保存 user，冲突请求先写入 | 请求身份预留和 first-wins 原文，009 独立 request_key 约束，真实空栈两种重试均保持消息数量 |
| R24 | P1 | Agent 并发版本分配或发布竞争 | 父 Agent 悲观锁，真实 PG 并发验证 |
| R25 | P1 | DOC_CHUNKED 占满 Outbox 待发布窗口 | 查询限定本发布器负责的聚合类型，饥饿反例 |
| R26 | P1 | jetcd gRPC 运行时版本不兼容 | 先收敛既有版本，再随安全批次统一至 1.86.0，真实 HTTP/2 KV 写读 |
| R27 | P1 | Outbox 与续租自动共用调度池 | 显式 taskScheduler 隔离，阻塞发布与慢续租反例 |
| R28 | P1 | 工具 schema 形状、MCP 规范名及合并 secret 校验错误 | 对象 JSON、规范名一致、最终配置校验，HTTP 参数回归 |
| R29 | P1 | KB 并发首次上传唯一键错误及重试身份丢失 | 原子 upsert、稳定 Kafka key、503 返回并保留重试标识 |
| R30 | P1 | Kafka 瞬时失败后越过失败 offset | 同一 fetched message 重试，成功或永久错误后再提交 |
| R31 | P1 | 旧 embedding 覆盖新文档切片，完成与 Outbox 分离 | 行身份校验、文档锁、完成和 Outbox 同事务 |
| R32 | P1 | 空 topic 入组后永久无 assignment | 只读等待分区 leader 后入组，冷启动及扩容真 Kafka 回归 |
| R33 | P1 | ingest 启动或监听失败仍以成功退出 | run(ctx) 返回错误，唯一 fatal 出口，实际子进程退出码 |
| R34 | P1 | embedding 模式误选和实际 pgvector 维度不符 | 显式 auto/mock/openai，启动时验证真实列维度 |
| R35 | P2 | 切片和向量逐条数据库往返 | COPY 和有界 batch，代际和事务约束不变，实测存储耗时下降 |
| R36 | P2 | 事件批量写仍多次往返 | 单 SQL CTE，最终正 token 基准中位耗时下降 45.7% |
| R37 | P2 | 演练忽略退出码、恢复及清理可能假通过 | 必要命令严格失败、finally 恢复、正负测试、所有权清理 |
| R38 | P2 | Console 缺行为 CI、格式和冷 PG 检查不充分 | 统一入口、前端 CI、真 PG/Kafka、格式非零失败 |
| R39 | P2 | CRLF 构建漂移、下载错误体被当插件执行 | HTML 换行规范化，三换行产物一致，下载显式 HTTP 失败与有界重试 |
| R40 | P3 | 架构表权责、迁移和验收证据分散 | ADR、升级回退说明、专属验收技能和本报告 |
| R41 | P1 | 构建工具链及旧依赖存在已发布修复公告 | Go 和 Java 运行栈升级、三生态严格门禁，本地与独立在线扫描复验通过，保留一条精确适用性记录 |
| R42 | P2 | 隔离验收依赖预先缓存镜像，冷主机不能直接启动 | 创建资源前按精确 tag 有界准备，记录 ID/digest，缓存不重拉，错误明确失败 |
| R43 | P1 | 新 run 的空直接 Worker 模型未冻结，跨部署恢复采用新的默认模型 | 创建快照时物化部署默认值，显式根模型与 Worker 默认独立，13 场景 race 五轮通过并重新冻结全量验收 |
| R44 | P2 | 自建 Redis 工厂忽略显式命令与建连超时 | 真实 Binder 红绿，分别映射两项配置，未设置时保持原默认和地址认证行为 |

调度池隔离是本轮续租设计在独立审查中发现的组合缺口。HTTP、Kafka、默认模型、工具历史和 cutoff=0 等缺陷均保留本轮失败证据，能够适配原始版本的反例另在基线复现。Worker 默认值漂移属于原有未冻结输入边界，根默认值冻结后仍存在子模型缺口。没有把新设计反例一概描述为原 main 已有问题。

Redis 超时配置缺口在原 main 已存在。补充暂停实验中约 60 秒后 fail-closed 符合未配置时的库默认行为，本轮没有据此推断生产 SLA 违约。确证缺陷是显式 350ms 与 750ms 仍被忽略。修复保留未配置的 60 秒命令与 10 秒建连默认值，隔离验收另行显式设置两项为 2 秒。详见[配置修复及红绿证据](admin-redis-timeouts-20261227.md)。

## 架构调整与取舍

| 关注点 | 调整前 | 调整后 |
| --- | --- | --- |
| 运行执行权 | Redis 断言后独立写库，事件隐式提升 token | Redis 准入后显式 PG claim，精确 token 写入，共同锁定 run |
| 请求输入 | 创建记录后仍可能采用调用方新输入 | 持久定义、原问题、初始历史及根和直接 Worker 有效模型成为恢复依据 |
| 历史事实 | 在线收到多少就保存多少 | Engine 事件为运行事实，Admin 对授权成功 run 只读补齐 messages |
| 运行与会话状态 | 异步身份、锁及事件收尾分散 | 明确准备、执行、持久化、释放边界 |
| 入库一致性 | 旧网络结果可能写入新切片 | 网络不占事务，写回按当前切片身份确认 |
| Kafka 冷启动 | Reader 先加入空 assignment | 等实际 topic 分区 leader 就绪，再启动消费组 |
| Redis 客户端配置 | 自建工厂忽略两项已绑定超时 | 显式值独立映射，未配置路径保持原样 |
| 验证交付 | 各模块命令和演练证据割裂 | 统一验证入口、隔离整栈、SHA manifest、独立验收、远程 CI |

保留 Java 控制面、Go 执行面和异步 Ingest 三服务。保留自研 ReAct、单层 Supervisor、at-least-once、request_id 幂等和 UNKNOWN 禁盲重试。没有增加分布式事务、工作流 DSL 或新基础设施。

arena 的两个独立设计均认为接管边界应是 PG claim 提交。比较了显式 OwnedStore、在 context 隐式携带 token 和仅在首次事件提升 token。选择显式内部接口，兼容旧 Store 签名，旧入口只允许 token=0 的未认领运行。它使调用方权限在审查中可见，错误遗留调用也会被数据库拒绝。接管不确定时获取更高 token，不能把相等 token 当作当前调用者身份。

Redis 获取与 PG claim 不构成分布式原子操作。旧写如果先取得行锁，可在 claim 前完成。claim 提交后旧 owner 的持久写被拒绝。外部副作用与 guard 也不能原子化，因此继续依赖幂等键、审计和 UNKNOWN 对账。

## 验证与证据

统一自动入口如下，运行凭据只从专用测试环境注入。

```powershell
pwsh -NoProfile -File scripts/verify.ps1 -Integration -KafkaIntegration -Security -CheckGeneratedAssets
```

本轮建立[项目专属验收技能](../../.agents/skills/verify-aegis/SKILL.md)，包括 Launch、Doctor、Drive、Evidence 和 Cleanup。隔离栈从空数据库、空 Kafka topic 启动，双 Engine、Redis、etcd、Kafka、pgvector 均实际运行。只有外部 OpenAI 兼容 HTTP 边界使用确定性 fixture，应用客户端、ReAct、工具、存储、队列和恢复路径使用真实实现。

`c5f9a20` 的 root 及独立工作树均完成 20/20 检查，Java 148 个单元测试和 28 个真实 PG 测试零失败、零跳过，Console 15 项测试通过。九条整栈流程也全部通过，随后新增 cutoff=0 反例在同版本真实失败，故不能用原九绿覆盖该缺陷。最终冻结、独立验收、远程 CI 与合并状态单列在[交付证据](delivery-20261227.md)，该页是最终状态依据。

| 真实流程 | 关键断言 |
| --- | --- |
| auth_rbac | 匿名拒绝、角色发布约束、真实登录 |
| agent_versioning | 创建、版本更新、发布冻结 |
| session_access | 本人访问、越权拒绝、ADMIN 运维、伪造 userId 无效 |
| chat_replay | 计算 42、有序 seq、严格续传、终态空后缀、从零重放及历史幂等 |
| knowledge | Admin 自动建 topic、消费、切片、向量和检索 |
| supervisor_mcp | 单层委派、私网 HTTP 被拒绝、stdio 热接入和真实 echo |
| confirmation | 先注册确认、人工确认、SSRF 仍生效、无意外副作用 |
| failures_cancel | 上游错误、流截断、取消、资源收尾 |
| failover | 先证明实际 owner，再终止该 Engine，后继 token 增加并成功恢复 |

浏览器通过正常页面完成登录、Agent 创建发布、计算器工具调用和答案 42，查看知识库 done、MCP 配置和健康 UP。截图和 HTTP actions、SQL 只读观察、容器日志、manifest、checks JSON 保存在本地 `artifacts/refactor-20261227/` 与隔离验收目录，公开页面只整理去除凭据后的结论和必要样本。

实际备份恢复仅使用新建一次性数据库，观测探针行数 1 → 0 → 1。没有把合成 orphan 扫描当作真实 owner 故障 RTO。没有关闭 SSRF、Ryuk 或 race 检查来获得通过。

Windows 并行验证曾耗尽提交内存，原始失败完整保留。后续仅限定子进程 `GOMAXPROCS=2`、`GOFLAGS=-p=2` 和 JVM 并行/堆上限，保留全部检查与断言，未修改系统 pagefile 或停止用户进程。默认 npm 镜像缺失 audit API，使用单次官方 registry 参数重试成功，未修改用户全局 registry。

## 数据升级与回退

新增消息列均可空，旧行保持。007 提供完成键，008 仅回填能够唯一关联的工具事件，009 为 user 请求身份提供独立约束。旧随机 trace、重复或歧义历史不能凭文本推断，保留原记录。

升级须排空旧 Admin，再依序迁移，验证索引和历史，随后启动新版本。旧实例继续写 NULL 无法获得完整幂等保证。回退先排空新 Admin，再回退应用代码，保留新增可空列、索引和全部旧数据。具体步骤和查询见[升级回退手册](../runbooks/message-completions-upgrade.md)。本轮没有对生产数据库执行这些步骤。

Go 执行权重构无需修改 run/checkpoint 表。HTTP/gRPC 请求字段和事件序号保持。新增 stream_complete 是无业务 id 的控制事件，Console 内部消费。会话权限有意收紧，历史 anonymous 会话仅 ADMIN 可运维。

Go 最低工具链有意提升至 1.26.12，Docker 构建同步固定该修复版本。Admin 保留 Java 17，框架迁移至 Boot 4.2.1，Jackson 2 兼容模块继续处理现有 JSON 契约。维护者需要同步构建环境和框架维护知识，安全修复依据和实际扫描边界见[依赖检查报告](dependencies-20261227.md)。

## 性能结果

最终依赖复测的事件正 token 批写中位数 2.819069 → 1.531456 毫秒，下降 45.7%。Ingest 每文档受控存储路径 169.576720 → 50.666060 毫秒，下降 70.1%。正确性检查增加的分配、持久读和补偿查询也明确列出。完整工作量、所有轮次、对照来源及成本见[性能报告](performance-20261227.md)。

## 经验沉淀与维护约束

1. 将持久身份、状态投影和唯一约束作为跨语言契约。新恢复路径必须同时验证原问题、工具交换和最终回答。
2. 恢复测试覆盖未收到首帧、部分收到、完成后续传和相同请求竞争。不能只从 seq>0 开始测试。
3. 所有受 owner 约束的数据库变更必须走 owned 方法，新工具执行入口必须传递 guard。
4. 对共享数据库、真实传输和进程退出采用实际边界测试。Mock 不能替代版本兼容和事务竞争验证。
5. 冷资源从不存在开始验收。不得先建 topic、重启服务或关闭防护掩盖启动问题。
6. 幂等键仅在权威身份明确时回填，不按内容去重，不删除旧重复行。
7. 演练同时测试失败、恢复和 finally。清理先验证标签和完整资源 ID，只删除本轮所有资源。
8. 性能同时保留错误、完整性和资源指标，异常轮次保留并标明条件。
9. CI 下载须检查 HTTP 错误和退出码。必要环境变量、数据库扩展和生成物漂移均应显式失败。
10. 独立审查产生新反例后重新冻结和验收。某阶段全绿不能替代最终版本的证据。
11. 自定义客户端工厂的回归应从真实配置绑定开始，覆盖显式值、各项独立设置和未配置默认。依赖升级通过不能替代配置是否实际生效的检查。

这些约束已落实到测试、统一验证、验收技能和迁移手册。后续维护应继续更新 feature 文档及真实 driver，而不能只更新本报告中的通过数字。

## 保留的能力边界

- 外部 LLM 与 embedding 为测试边界 fixture，没有真实模型质量或检索效果认证。
- 保留 at-least-once，外部副作用 UNKNOWN 需要人工对账，Worker 恢复可能重做执行。
- 历史空模型快照仍按当前部署默认值解析。新 run 冻结根及直接 Worker 的空模型，Worker 默认取创建时部署默认值，与显式根模型独立。没有递归启用嵌套委派，也没有猜测或回填历史部署值。
- MemoryStore 开发模式缺少共享 PG 成功证明，不能补齐未收到的持久工具历史或证明终态空后缀。
- 旧无 trace、整轮无输出和关联歧义历史无法可靠无损重建。
- 首次请求如果没有已知 session，且 session 元数据也完全丢失，客户端不能从空信息推断原 session。
- 没有生产部署、云 SLA、长时 soak、真实集群升级或完整第三方供应链认证。本轮 npm 和 Go 漏洞检查属于当时数据库快照。
- Maven 保留一条精确的 JJWT 公告适用性记录，当前没有公告所需的解密配置。记录绑定源码并于 2027-01-27 到期，不能将其描述为全部依赖零公告。
- Jackson 2 兼容模块需要后续独立迁移，必须保持公开 JSON 回归覆盖。

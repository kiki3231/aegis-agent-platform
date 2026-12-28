# 软件冻结版本独立验收摘要

独立验收固定软件提交 `fd09d7be4532b39644e73147e1cc9d7c4877573f`，在新建 detached 工作树完成。审查者使用独立上下文和相同模型，未修改生产代码或正式测试。

统一命令 `scripts/verify.ps1 -Integration -KafkaIntegration -Security -CheckGeneratedAssets` 首次运行 26 项全部通过，退出码为 0。保留全部 race 与业务断言。实际结果包括 54 项验收脚本合同、12 项审计合同、Engine 24 个有测试包、Ingest 7 个有测试包、Console 15 项、Java 单元及真实 HTTP 155 项、真实 PostgreSQL 49 项。Java 与 Console 跳过数为 0。真实 PG/Kafka 合同、生成资产一致性和安全门禁均通过。

追加独立 Redis Binder 七例通过，验证双显式超时、单项配置、null 默认、地址密码和时间单位。Redis 正式故障脚本经只读安全审查，另有四项独立离线失败/恢复场景通过。实际整栈 Redis 暂停与恢复记录由主验收单独提供。

Worker 原模型漂移反例在请求重试与后台恢复均实际执行 A/A/A。显式 root 与 Worker 默认值独立，caller protobuf 不变，持久快照逐字节保留。旧空 Worker 快照维持原兼容语义。原审计只调整新建空 Worker 的存储期望，实际执行强断言保留。queued takeover、坏 checkpoint、默认模型配额、工具历史、cutoff 0 和迁移回归均通过。追加 Java 25 项加真实 PG 42 项全部零失败、零错误、零跳过。定向计数与全量存在重叠。

执行范围内未发现未解决的阻断性反例。外部副作用仍为至少一次，UNKNOWN 结果需要对账。旧歧义消息保留，007–009 完整身份保证需要共用 PG 并排空旧 Admin。JJWT 保留一项绑定精确配置及到期日的适用性例外，当前无 JWE 解密配置且普通输入拒绝验证通过。安全结论受扫描范围及公告快照约束。

本次独立验收未执行新业务整栈、浏览器、真实外部模型、生产压测、容器构建和完整容器审计。后续纯文档提交可在 tree 差量确认后关联本验收。

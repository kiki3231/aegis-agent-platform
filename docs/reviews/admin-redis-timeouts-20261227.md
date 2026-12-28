# Admin Redis 超时配置修复

基线为 `2dabad56eb8e94e8cccc11bc3a3c5fc760235011`。该问题在 Boot 升级前的 `a0cdff2` 已存在。

## 确认的问题

`RedisConfig` 自建 `LettuceConnectionFactory` 只传递 host、port 和 password。显式设置的 `spring.data.redis.timeout` 与 `spring.data.redis.connect-timeout` 虽然能绑定到 `DataRedisProperties`，仍被工厂忽略。

隔离探针将两项配置设为 350ms 和 750ms，实际读取工厂配置仍分别为 60 秒和 10 秒。探针没有连接 Redis，也没有访问业务数据。`RedisConfigTest` 随后通过真实 Binder 和真实工厂配置复现，修复前五项测试中三项失败。

未显式配置时，命令等待的 60 秒和 socket 建连的 10 秒来自当前库默认值。因此隔离服务 pause 后约 60 秒返回 `REDIS_UNAVAILABLE` 与默认边界一致。本轮没有将该时长判断为生产 SLA 违约。

## 最小调整

- 两项均未配置时继续走原构造路径，保留原 `clientOptions` 为空和 60 秒、10 秒默认值。
- 显式读超时映射到 `LettuceClientConfiguration.commandTimeout`。
- 显式建连超时映射到 `ClientOptions.socketOptions` 的 `connectTimeout`，保留 Spring Data builder 的命令超时选项。
- 单项配置不会覆盖另一项，host、port 和 password 行为保持。
- 没有新增默认值、依赖、配置键或业务分支，没有设置生产 2 秒超时。

映射依据为 [Boot 配置属性说明](https://docs.spring.io/spring-boot/appendix/application-properties/index.html)、[Spring Data Redis 客户端配置说明](https://docs.spring.io/spring-data/redis/reference/redis/drivers.html) 和 [Boot 4.2.1 官方源码包](https://repo.maven.apache.org/maven2/org/springframework/boot/spring-boot-data-redis/4.2.1/spring-boot-data-redis-4.2.1-sources.jar) 中的 `LettuceConnectionConfiguration`。其 `applyProperties` 第 162–163 行映射读超时，`createClientOptions` 第 201–203 行映射建连超时。当前 [Lettuce 源码包](https://repo.maven.apache.org/maven2/io/lettuce/lettuce-core/7.8.0.RELEASE/lettuce-core-7.8.0.RELEASE-sources.jar) 的 `RedisURI.DEFAULT_TIMEOUT` 和 `SocketOptions.DEFAULT_CONNECT_TIMEOUT` 分别为 60 秒和 10 秒。

## 验证和回退

`RedisConfigTest` 覆盖未配置、仅读超时、仅建连超时、同时配置，以及地址与密码兼容。测试不初始化客户端连接，不依赖外部 Redis。原有业务回归和 PostgreSQL 集成检查保持原断言。

修复后定向五项测试全部通过，配置探针分别读取到 350ms 与 750ms，同时确认未配置仍为 60 秒与 10 秒。完整 `postgres-it` 验证通过 204 项 Java 检查，包含 155 项单元与 HTTP 测试、49 项真实 PostgreSQL 测试，失败、错误和跳过均为零。安全门禁十二项测试通过，重新解析 161 个运行坐标后的在线审计保持一个已评审公告、零阻断和零失效例外。

本地证据位于 `artifacts/admin-redis-timeouts/`，包含 `timeout-contract-red.txt`、`timeout-contract-green.txt`、`redis-config-red.txt`、`redis-config-green.txt`、`redis-final-verify.txt`、`security-gate-unit.txt` 和 `security-gate/report.json`。真实 pause 后公开 Chat 的时长和恢复由根任务的独立验收栈验证，单元配置测试不替代该端到端结果。

回退本次生产改动即可恢复旧工厂配置行为，不涉及数据迁移。回退也会再次忽略上述显式超时配置。其他 Redis Boot 配置项的支持范围本轮保持原样。

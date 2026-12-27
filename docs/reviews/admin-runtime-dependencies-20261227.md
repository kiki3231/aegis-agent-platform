# Admin 运行依赖安全审查

本次审查以 `a0cdff2` 为稳定基线，范围为 `agent-admin` 实际解析的 Maven compile/runtime 依赖。审查日期为 2026 年 12 月 27 日。测试依赖、Go 依赖和外部服务镜像由其他验收负责。

## 诊断和调整

基线 135 个运行坐标命中 OSV 的 169 个不同公告，共 172 个坐标与公告组合。这是版本范围匹配结果，不能据此认定有 169 个可达漏洞。Tomcat、Netty、Spring、Jackson、压缩库和 Kafka 均有已发布的后续修复。

Spring Boot 3.5 的公开最新版本为 3.5.16，其 Spring Framework 6.2.19 后续部分修复仅提供商业版本。官方 [Framework 6.2.20 公开发布请求](https://github.com/spring-projects/spring-framework/issues/37227) 已说明该维护边界。经技术负责人授权，本轮迁移到公开稳定的 Boot 4.2.1，保留 Java 17。

| 组件 | 基线 | 本轮实际解析版本 |
| --- | --- | --- |
| Spring Boot | 3.3.5 | 4.2.1 |
| Spring Framework | 6.1.14 | 7.1.1 |
| Spring Security | 6.3.4 | 7.2.1 |
| Tomcat | 10.1.31 | 11.0.30 |
| Netty | 4.1.114.Final | 4.2.22.Final |
| gRPC | 1.64.1 | 1.86.0 |
| jetcd | 0.7.7 | 0.8.8 |
| Protobuf Java / util | 4.29.3 / 3.25.1 | 4.36.2 / 4.36.2 |
| Jackson 2 databind | 2.17.2 | 2.21.9 |
| Kafka client | 3.7.1 | 4.4.0 |
| LZ4 | org.lz4 1.8.0 | at.yawk.lz4 1.11.4 |
| Snappy | 1.1.10.5 | 1.1.10.9 |
| PostgreSQL JDBC | 42.7.4 | 42.7.15 |

迁移依据为 [Boot 官方迁移说明](https://github.com/spring-projects/spring-boot/wiki/Spring-Boot-4.0-Migration-Guide)、[Java 运行要求](https://docs.spring.io/spring-boot/system-requirements.html) 和 [4.2.1 官方发布 POM](https://repo.maven.apache.org/maven2/org/springframework/boot/spring-boot-dependencies/4.2.1/spring-boot-dependencies-4.2.1.pom)。本轮调整 starter、Redis 配置属性的包名、测试模块和 Mockito 注解。原断言保持，显式保留 `grpc-grpclb` 运行能力。

现有业务代码继续使用 Jackson 2。`spring-boot-jackson2` 和 `spring.http.converters.preferred-json-mapper=jackson2` 保留 HTTP JSON 行为。Boot 同时管理的 Jackson 3 不用于切换公开数据契约。Protoc 仍固定为 4.29.3，生成协议内容没有变化。升级不增加数据库迁移。

## 唯一剩余公告及适用条件

最终 161 个运行坐标只命中一个公告。

| 坐标 | 版本 | 公告 | 本项目判断 |
| --- | --- | --- | --- |
| io.jsonwebtoken:jjwt-impl | 0.12.6 | [GHSA-j78m-9g88-c867 / CVE-2026-142242](https://osv.dev/vulnerability/GHSA-j78m-9g88-c867) | 公告要求 JWE 解密及后续解压。当前唯一 parser 在 `JwtService`，只配置 `verifyWith` 和 `parseSignedClaims`，没有 `decryptWith` 或解密 key locator。普通 JWE 行为测试确认因找不到解密 key 而拒绝。该前置条件当前不成立。 |

公告未列出已发布修复版本，0.13.0 也在受影响范围内。本轮没有将其升级为不受影响的声明，没有构造压缩输入或漏洞利用。JJWT 官方文档分别说明 [JWS 验签和 JWE 解密配置](https://github.com/jwtk/jjwt/blob/0.12.6/README.adoc)。启用 JWE、改变 parser 所有者或修改 `JwtService` 前必须重新评审该公告。

LZ4 和 Snappy 的七条中间候选命中已通过 1.11.4 和 1.1.10.9 实际消除。最终未将它们纳入例外。

## 可重复门禁

从仓库根目录执行以下命令。首先导出当前解析结果，随后运行在线检查。

```powershell
mvn --batch-mode --no-transfer-progress -f agent-admin/pom.xml dependency:list '-DincludeScope=runtime' '-DoutputFile=../artifacts/admin-dependencies/runtime-current.txt' '-DappendOutput=false'
python agent-admin/tools/audit_runtime_dependencies.py --runtime-list artifacts/admin-dependencies/runtime-current.txt --report-dir artifacts/admin-dependencies/gate-current
python -m unittest discover -s agent-admin/tools -p 'test_*.py'
```

脚本通过 [OSV 官方批量 API](https://google.github.io/osv.dev/post-v1-querybatch/) 检查每个坐标，跟随全部分页，并下载命中公告。未知命中、网络错误、响应缺项、重复分页令牌和空依赖清单均返回非零。生成的 `report.json` 保留依赖、公告、精确例外及检查结果。

唯一例外位于 [dependency-advisory-exceptions.json](../../agent-admin/dependency-advisory-exceptions.json)，同时绑定坐标、版本、公告、归一化 UTF-8/LF 源码 SHA-256 和唯一 parser 所有者。版本变化、公告不再命中或绑定源码变化均需要更新评审。该记录在 2027 年 1 月 27 日到期，到期后门禁失败，需重新核对修复发布和适用条件。没有通配忽略或严重性阈值过滤。

## 验证和证据

- 稳定基线的在线门禁返回失败，保留全部未评审匹配。补丁候选在线门禁仅接受上表精确适用性记录。
- 原有 197 项 Java 检查全部通过，包含 148 项单元与真实 HTTP 测试、49 项真实 PostgreSQL 集成测试，失败、错误和跳过均为零。
- 补充普通 JWE 拒绝和旧 JSON 合同后，最终完整运行 199 项，包含 150 项单元与 HTTP 测试、49 项真实 PostgreSQL 集成测试，失败、错误和跳过均为零。
- `SecurityHttpErrorTest` 通过真实 Tomcat 和 JWT 检查匿名 401、角色 403、业务 400/404/500 以及异步响应。
- `EtcdTransportCompatibilityTest` 保留版本一致性断言，并以真实 jetcd 客户端通过 HTTP/2 完成 put/get。
- `JwtServiceTest.encryptedClaimsAreRejectedWithoutAnyDecryptionKey` 验证普通 JWE 因解密 key 不存在被拒绝，不使用攻击载荷。
- 真实 HTTP JSON 回归使用原 `WorkerRefRequest`，验证 snake_case、中文、嵌套定义、数组以及未知字段兼容。
- 扫描脚本的十二项测试覆盖分类器坐标、空清单、截断坐标、分页、错误响应类型、精确例外、失效例外、到期例外、源码变更和网络故障。截断坐标、到期例外和错误响应类型均保留修复前失败记录。

原始本地证据位于 `artifacts/admin-dependencies/`，包含 `runtime-before.txt`、`runtime-candidate.txt`、`osv-before-findings.json`、`osv-candidate-findings.json`、`gate-before/report.json`、`gate-final/report.json`、`boot4-http-first.txt`、`boot4-full-first.txt`、`boot4-final-verify.txt`、`audit-gate-unit.txt`、`audit-gate-edge-red.txt`、`audit-gate-schema-red.txt`、`audit-gate-final-unit.txt` 和 `jjwt-applicability-green.txt`。审查汇总保留为 [基线公告清单](evidence/admin-runtime-before-20261227.csv) 和 [最终公告清单](evidence/admin-runtime-final-20261227.csv)。

初次迁移编译和兼容测试的失败记录也保留。`LocalServerPort` 使用原有包名。jetcd 不再传递的 grpclb 通过显式依赖恢复，测试断言未删减。验证使用独立 Maven Central settings 绕开本机旧 HTTP 镜像，未修改机器全局配置。

## 交付边界

本轮不声称所有公告均可达，也不声称依赖扫描可以证明应用完全安全。Jackson 2 兼容模块存在未来移除计划，后续应独立迁移并验证 JSON 契约。Boot、Tomcat、Hibernate、Kafka 客户端均跨主版本，除模块测试外，仍需在最终集成提交上执行统一真实业务旅程和 CI。

回退点为 `a0cdff2`，不涉及新 schema。回退会恢复本报告记录的旧依赖公告匹配，不能作为长期安全方案。

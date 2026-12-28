# 2026-12-27 依赖安全检查

## 范围和判断方法

Go 使用固定版本 `golang.org/x/vuln/cmd/govulncheck@v1.11.0` 扫描两个模块的实际源码和构建工具链。默认文本格式发现受影响调用时以非零退出，工具或公告服务错误也保留为失败。没有使用会忽略漏洞退出状态的 JSON 格式作为通过条件。行为依据见 [govulncheck 官方文档](https://pkg.go.dev/golang.org/x/vuln/cmd/govulncheck)。

npm 使用锁文件向官方 registry 执行 audit。默认本机镜像没有实现 audit API，首次返回 404，随后通过该次命令的 `--registry=https://registry.npmjs.org` 重试，返回零条公告。没有修改用户全局 registry，也没有通过调整 audit-level 隐藏低级别结果。[npm 官方文档](https://docs.npmjs.com/cli/v11/commands/npm-audit/)说明该命令的报告和退出语义。

扫描是公告数据库在执行时的快照，静态调用图可能包含保守估计。扫描结果不等同于已发生攻击，不包括真实外部服务或完整容器供应链认证。本轮只实施防御性版本修复，没有构造漏洞利用。

## Go 基线发现与修复版本

修复前 Engine 报告 37 条 symbol 级公告，Ingest 报告 25 条，其中标准库和依赖条目重叠，不能相加解释为独立漏洞总数。原始失败日志完整保留在本地验收目录。

| 组件 | 原版本 | 本轮选择 | 依据 |
| --- | --- | --- | --- |
| Go 工具链 | 实际 1.26.4，模块最低 1.25.0 | 最低 1.26.12 | [官方稳定下载列表](https://go.dev/dl/?mode=json)、[GO-2026-7052](https://pkg.go.dev/vuln/GO-2026-7052) |
| pgx/v5 | 5.7.4 | 5.9.2 | [GO-2026-5004](https://pkg.go.dev/vuln/GO-2026-5004) |
| grpc-go | 1.77.0-dev | 1.83.2 稳定版 | [GO-2026-6443](https://pkg.go.dev/vuln/GO-2026-6443)、[GO-2026-6348](https://pkg.go.dev/vuln/GO-2026-6348) |
| OpenTelemetry | 1.37.0 | 1.47.0 对齐系列 | [GO-2026-6974](https://pkg.go.dev/vuln/GO-2026-6974) |
| x/net | 0.53.0 | 0.64.0 | Go 公告及模块依赖约束 |
| x/text | 0.36.0 或 0.23.0 | 0.44.0 | [GO-2026-6629](https://pkg.go.dev/vuln/GO-2026-6629)，并满足 x/net 的传递依赖下限 |
| klauspost/compress | 1.18.0 或 1.15.9 | 1.20.2 | [GO-2026-6865](https://pkg.go.dev/vuln/GO-2026-6865) |
| etcd Go 客户端系列 | 3.5.17 | 3.5.33 | [GO-2026-6107](https://pkg.go.dev/vuln/GO-2026-6107)，即使受影响包未导入也同步修补 |

gRPC 的 1.83.1 不能同时覆盖上述两份公告，因此使用 1.83.2。最初按公告单独指定 x/text 0.41.0 时，Go 模块求解明确拒绝，原失败保留。之后采用 x/net 0.64.0 要求的 0.44.0，未使用 replace、强行降级或删除依赖校验。

两个 go.mod、go.sum 与 Go Docker 构建阶段一起更新。Go 最低版本提升是有意的构建环境变化，需要维护者同步本机和 CI。HTTP/gRPC 消息定义和数据结构没有因此改变。依赖更新后仍需重新完成 race、真实 PG/Kafka、协议生成物、整栈与独立验收，最终状态见[交付证据](delivery-20261227.md)。

两个 Go 运行镜像同步从 Alpine 3.20 升至 3.24。官方发布表显示前者标准支持已于 2026-04-01 结束，后者标准支持至 2028-06-01，见 [Alpine 发布支持表](https://alpinelinux.org/releases/)。非 root 用户和入口命令保持。该调整仍不等同于完整镜像漏洞认证。

## 工程约束

新增 `make security`，并在统一 PowerShell 验证入口提供 `-Security`。CI 的 Dependency Audit job 执行相同 Go、npm 和 Maven 检查。公告源不可用或工具失败应阻止通过，先定位环境原因再重跑，不能将错误归零。

```powershell
pwsh -NoProfile -File scripts/verify.ps1 -Integration -KafkaIntegration -Security -CheckGeneratedAssets
```

Go 的 `go` 指令用于约束最低工具链，[官方工具链文档](https://go.dev/doc/toolchain)说明了自动选择和下载行为。当前两个模块固定最低 1.26.12，CI 根据 go.mod 选择版本，Docker 构建使用相同修复版本。

## Maven 审查

Admin 从 Spring Boot 3.3.5 迁移到公开稳定的 4.2.1，保留 Java 17，并显式使用 Jackson 2 兼容模块保持既有 HTTP JSON 行为。同步更新 Framework、Security、Tomcat、gRPC、jetcd、Protobuf Java、Kafka 和压缩库的修复版本。此前 gRPC 1.64.1 收敛是运行时兼容问题的中间修复，最终 gRPC BOM 为 1.86.0。

以固定 Maven Dependency Plugin 3.11.0 导出实际 compile/runtime 坐标，随后通过 OSV 完整分页查询。`includeScope=runtime` 包含 runtime 和 compile 依赖，`appendOutput=false` 覆盖旧结果，参数依据见 [Maven 官方文档](https://maven.apache.org/plugins/maven-dependency-plugin/list-mojo.html)。网络、格式、空清单、分页缺失以及未知公告均阻止通过。

基线 135 个运行坐标命中 169 个不同公告，这些是版本匹配，尚未证明运行可达。最终 161 个坐标仅命中 `io.jsonwebtoken:jjwt-impl:0.12.6` 的一条公告。该公告要求 JWE 解密及后续解压，当前唯一 parser 只执行 JWS 验签，没有解密密钥配置。普通拒绝测试和源码审查支持当前前置条件不成立的判断。例外精确绑定版本、公告、源码哈希、parser 所有者，并于 2027-01-27 到期。它仍作为残余跟踪，不能将该结果表述为 Maven 零公告。

完整版本表、官方依据、去除凭据的前后匹配清单、维护和回退边界见 [Admin 运行依赖安全审查](admin-runtime-dependencies-20261227.md)。框架跨主版本的最终整栈与独立验收状态见[交付证据](delivery-20261227.md)。

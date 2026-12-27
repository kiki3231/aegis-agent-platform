---
name: verify-aegis
description: 验证 Aegis 控制台与公开 HTTP/SSE 业务流程，在独立 Docker 环境执行权限、版本、对话恢复、知识入库、MCP、人工确认及故障恢复验收。用于跨模块修改后的真实验收与证据采集。
disable-model-invocation: true
---

# Verify Aegis

在仓库根目录执行。主用户入口为 Admin 托管的 React 控制台及 `/api/v1` HTTP/SSE 接口，Engine 的 gRPC 与数据库只用于运行及只读证据核对。

## Launch

需要 PowerShell 7、Python 3、Node 24、JDK 17、Maven、Go 1.26.12 或更新兼容的安全修复版本，以及运行 Linux 容器的 Docker。先运行 `git status --short` 并记录 HEAD。验收过程不修改生产配置，也不读取本机 `.env` 或外部模型密钥。

```powershell
$evidence = [System.IO.Path]::GetFullPath("artifacts/verification/$(Get-Date -Format 'yyyyMMdd-HHmmss')")
pwsh -NoProfile -File scripts/verification/launch.ps1 -EvidenceDirectory $evidence
if ($LASTEXITCODE -ne 0) { throw 'Verification launch failed' }
$state = Join-Path $evidence 'state.json'
```

启动器执行锁定依赖安装、Console 测试及构建、Admin verify，并构建 Linux Engine、ingest 和 MCP 示例。每次创建独立网络、随机端口和带 `aegis.verify.id` 标签的十个容器。PostgreSQL 从空 tmpfs 初始化完整 schema，Admin 提供隔离的 admin、developer、viewer 开发账号，密码与用户名相同。

创建容器及网络前会按精确标签检查本地镜像，仅拉取缺失镜像。镜像准备总期限为 600 秒，单次拉取最多 120 秒，daemon、registry 或 inspect 失败直接终止，不会伪报尚未创建资源的清理结果。`images-preparation.json` 记录每条命令及结果、镜像 ID 和 RepoDigests。已有缓存保持原样，Compose 随后的启动使用 `--pull never`。Go 服务使用 Alpine 3.24 运行时。

启动成功必须生成 `state.json`，且 Doctor 全部通过。仅有 PostgreSQL 进程存活不足以认定可用。状态文件中的 `urls.admin` 是本轮浏览器入口。两个 Engine 共用本轮独立依赖，Admin 连接 engine-a，engine-b 执行接管恢复。

隔离环境显式设置 Admin 的 `spring.data.redis.timeout=2s` 和 `spring.data.redis.connect-timeout=2s`，用于验证应用尊重调用方配置。生产未设置这两个属性时保留原命令超时 60 秒、建连超时 10 秒，本验收设置不构成生产超时要求。

外部模型边界使用 `provider_fixture.py` 的 OpenAI 兼容 HTTP 服务，应用自身的 HTTP 客户端、SSE 解析、ReAct、工具与持久化路径保持真实。Embedding 使用明确的 mock 模式。本验收不证明真实模型质量、外部 Embedding 质量或生产容量。

## Doctor

```powershell
python scripts/verification/stack.py doctor --state $state
if ($LASTEXITCODE -ne 0) { throw 'Verification doctor failed' }
```

Doctor 只读核对本轮资源标签、容器与依赖健康、实际映射端口及版本信息。状态异常时先运行 Doctor，再读取本轮日志。不要转而驱动用户原有环境。

## Drive

```powershell
python scripts/verification/drive.py --state $state
if ($LASTEXITCODE -ne 0) { throw 'Business journey failed' }
```

默认运行全部映射流程。单项复现使用 `--feature auth_rbac`，可重复传入 `--feature`。完整范围见 [feature map](features/README.md)。所有写操作经公开用户 API，数据库查询只用于核对结果。故障流程只操作标签匹配的本轮容器，结束时恢复容器并等待就绪。

完整交付还执行[Redis 不可用流程](features/redis-unavailable.md)，暂停并恢复同一标签和不可变 ID 的隔离 Redis。必须证明故障请求零 LLM、零持久 run，恢复后的新请求成功，旧请求没有延迟执行，并等待容器 health 后通过严格 Doctor。

```powershell
python scripts/verification/redis_probe.py --state $state
if ($LASTEXITCODE -ne 0) { throw 'Redis failure probe failed' }
```

浏览器补充验收应打开 `urls.admin`，通过“登录控制台”登录，依次检查“Agent 管理”“对话调试”“工具与 MCP”“知识库 RAG”“系统状态”。按实际可访问名称定位控件，记录输入动作、结果画面和关联服务证据。禁止通过脚本修改 React 状态、localStorage 或数据库来伪造用户流程。

## Evidence

```powershell
python scripts/verification/stack.py capture --state $state
```

证据保留在 `$evidence`。构建检查记录命令、退出码、耗时和二进制 SHA256。每次 Drive 创建 `journeys-*`，其中 `actions.json` 保存用户请求、SSE 事件及只读侧效应检查，`results.json` 保存逐项结果、commit 和 stack ID。认证令牌不写入动作记录。Capture 保存各容器日志、inspect 和镜像身份。

成功要求动作与最终状态相互对应。不能仅凭 HTTP 200、最终截图或 readiness 宣称整条链路通过。确认工具的私网地址应被 SSRF 防护拒绝，必须验证夹具 `side_effects=0`。真实 owner kill 必须先证明 Redis lease 属于被终止实例，再证明存活实例取得更高持久 fencing token 并完成同一 run。

## Cleanup

```powershell
python scripts/verification/stack.py cleanup --state $state
if ($LASTEXITCODE -ne 0) { throw 'Verification cleanup failed' }
Get-ChildItem -LiteralPath $evidence
```

清理前逐项核对资源名称和所有权标签，只删除本轮容器与网络。重复清理应安全完成，标签不符必须拒绝。无论成功或失败，都先 Capture 再 Cleanup。证据、二进制 manifest 与状态文件保留，不得递归删除证据目录。

## Helpers

| Helper | 用途 |
| --- | --- |
| `scripts/verification/launch.ps1` | 构建并启动全隔离环境 |
| `scripts/verification/stack.py` | launch、doctor、capture、cleanup 生命周期 |
| `scripts/verification/drive.py` | 公开 API/SSE 用户流程及只读侧效应证明 |
| `scripts/verification/redis_probe.py` | 隔离 Redis 暂停、请求拒绝、恢复和零延迟执行证明 |
| `scripts/verification/provider_fixture.py` | 仅替代外部模型 HTTP 边界，包含完整、截断、错误和慢响应 |
| `scripts/verify.ps1` | 格式、静态检查、race、Console、Java、Compose、演练及真实 PG 合同 |

```powershell
python -m unittest discover -s scripts/verification -p 'test_*.py' -v
pwsh -NoProfile -File scripts/verify.ps1 -CheckGeneratedAssets
pwsh -NoProfile -File scripts/verify.ps1 -Integration -KafkaIntegration -Security -CheckGeneratedAssets
```

`scripts/verify.ps1 -Integration` 额外要求专用可丢弃 PostgreSQL 的 `INGEST_TEST_POSTGRES_DSN`、`RAG_TEST_POSTGRES_DSN`、`AEGIS_TEST_JDBC_URL`、`AEGIS_TEST_DB_USER` 和 `AEGIS_TEST_DB_PASSWORD`。禁止指向生产数据库。Windows Docker Desktop 运行 Testcontainers 时使用 `TESTCONTAINERS_DOCKER_SOCKET_OVERRIDE=/var/run/docker.sock`，保留 Ryuk 清理机制。

`scripts/verify.ps1 -KafkaIntegration` 还会执行真实分区发现回归，要求 `KAFKA_TEST_BROKERS` 指向一次性 broker，且 advertised listener 对执行测试的主机可达。隔离栈 broker 仅发布容器内部地址，相关测试应在同一 Docker 网络运行。CI 的 Kafka Contracts 使用独立 broker 执行带 race 的同一测试。

`-Security` 使用固定版本的 govulncheck 检查两个 Go 模块，向官方 npm registry 查询锁定依赖的公告，并以固定 Maven Dependency Plugin 3.11.0 导出当前 runtime/compile 坐标后查询 OSV。它需要网络，工具或公告源不可用时应失败并保留日志，不得当成零漏洞。Go 扫描使用实际构建工具链，更新 Go 版本后重新运行。默认 npm 镜像可能没有 audit API，因此此命令只对该次检查显式选择官方 registry，不修改全局配置。

Admin 唯一公告适用性例外绑定精确坐标、版本、公告、源码哈希、parser 所有者和复审到期日。新增命中、源码变化、例外失效或到期必须失败，先重新评审，不能扩展通配忽略。方法和当前边界见 [Admin 依赖审查](../../../docs/reviews/admin-runtime-dependencies-20261227.md)。

新增或改变用户流程后同步 feature map，并用 `/maintain-verification-skill` 维护覆盖范围。技能变更后重新执行 Launch、Doctor、映射流程、Capture、Cleanup，并确认清理后证据仍存在。

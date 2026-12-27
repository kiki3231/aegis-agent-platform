# 摄取进程退出语义验收

## 问题与修改

原启动入口在消费者返回不可恢复错误后记录日志，随后正常返回，使进程退出码为零。HTTP 监听失败也只记录日志，消费者仍继续运行。

入口现通过 `run(ctx) error` 管理资源生命周期，由 `main` 统一以非零状态退出。消费者错误通过返回值传递，HTTP 监听错误进入同一关闭流程。正常取消会停止消费者、关闭 HTTP 服务并释放连接池，退出码保持零。已经返回的消费者无需再次等待原有的两秒退出窗口。

## 红绿证据

`TestConsumerFatalErrorReachesProcessBoundary` 在保留原错误处理方式时失败，实际返回的错误为 `nil`。改为向上传递消费者错误后通过。该单测直接断言错误链与消费者完成状态。

真实子进程测试同时覆盖了如下行为。

| 场景 | 实际结果 |
| --- | --- |
| 本机新分配后关闭的端口模拟 PostgreSQL 不可用 | 非零退出，未开始摄取 |
| 一次性 PostgreSQL 中的唯一 schema 使用 vector(1536)，配置维度为 3 | 非零退出，未开始摄取 |
| 有效 PostgreSQL，HTTP 端口被本测试占用 | 非零退出，消费者和 HTTP 生命周期完成清理 |
| 有效 PostgreSQL，Kafka 不可达，取消服务上下文 | 正常退出零，输出关闭日志 |

真实消费者 commit 错误的传递由单测注入覆盖。真实子进程使用 PostgreSQL 启动错误、向量维度错误和 HTTP 监听错误验证进程边界。

```sh
go test -race ./cmd -count=1 -v
INGEST_TEST_POSTGRES_DSN='<disposable PostgreSQL DSN>' go test -race -tags integration ./... -count=1
go vet ./...
go build -o ./bin/agent-ingest ./cmd
```

本轮使用 Go 1.26.4。全部 integration race 测试通过，命令入口测试耗时 6.017 秒。集成测试只在专用一次性 PostgreSQL 中创建与删除 `aegis_ingest_exit_` 前缀的唯一 schema，未使用现有业务表写入数据。

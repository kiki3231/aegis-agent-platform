# Kafka 冷启动与分区发现回归

## 故障证据

2026-12-27 的空库隔离栈中，Admin 成功将文档写入 `doc.ingest`，90 秒内仍未完成摄取。只读检查发现如下状态。

- Kafka group `verification-ingest` 为 `Stable`，有一个活跃成员，分配分区数量为零。
- `doc.ingest` 存在三个分区，其中分区 1 有一条消息。
- PostgreSQL 的 `ingest_inbox` 仍为空，摄取进程只有正常启动日志。
- Broker 在 16:45:31.044 UTC 收到自动创建主题请求，16:45:31.049 UTC 完成消费者分配，16:45:31.073 UTC 起才建立主题分区。

`kafka-go v0.4.49` 的 `ReaderConfig.WatchPartitionChanges` 默认关闭。首次分配早于主题创建时，消费者可以持续保留空分配。已有主题扩容后也会遗漏新增分区。

## 修复

第一轮为消费 Reader 启用 `WatchPartitionChanges`，沿用库的五秒轮询默认值。该修改解决已有主题扩容，最终空栈验证发现冷启动仍会进入零分区分配。

进一步检查 `kafka-go v0.4.49` 的 `Generation.partitionWatcher`，发现它在分组完成后另行读取一次分区数量作为监测基线。空分配后若主题恰好建立，watcher 基线已经是三个分区，此后分区数保持不变，无法发现此前的分配结果遗漏了这些分区。

最终实现让已启动的 Runner 只读等待主题 metadata，确认主题存在、分区非空且各分区 leader 可用后才构建 Reader 并加入消费组。等待不会创建主题，支持上下文取消和 Close，临时网络及 Kafka 可重试错误继续等待，鉴权、非法主题及其他永久错误向进程传递。专用 metadata transport 由适配器拥有并清理。后续分区扩容仍使用分区监测机制。现有消费者组、起始 offset、同步提交与处理失败重试语义保持兼容。

## 验证

新增配置及 metadata 就绪、永久错误、网络重试、并发取消和资源关闭回归测试。`kafkaintegration` 包含两个真实 Kafka 测试。

- 启动 Runner 后等待两秒，证明主题仍不存在，再由外部创建主题、写入消息，核对 handler 收到内容且 Kafka 持久提交 offset 为 1。
- 先消费分区 0，再将同一主题扩容为两个分区，仅向新增分区 1 写入消息，要求 25 秒内收到。

| 检查 | 修改前 | 修改后 |
| --- | --- | --- |
| Reader 配置回归测试 | 失败，未启用分区监测 | 通过 |
| 真实 Kafka 新分区消息 | 25 秒超时失败 | 5.28 秒收到并通过 |
| 先启动 Runner 后创建主题 | 原 Reader 提前触发建主题，2.08 秒断言失败 | 3.13 秒内验证主题未创建、外部创建、消费及持久 offset |
| 保留已有主题扩容回归 | 第一轮通过 | 最终实现 5.19 秒通过 |
| `go test -race ./...` | 已有基线通过 | 通过 |
| `go vet ./...` | 已有基线通过 | 通过 |

本轮环境为 Go 1.26.4、Kafka 3.7.2、Docker 29.6.1，消费者测试二进制以 `GOOS=linux GOARCH=amd64 CGO_ENABLED=0` 构建，在隔离栈网络内运行。每次测试创建唯一主题与消费者组，测试结束删除该主题。临时测试容器带本轮资源标签，并使用 `--rm` 自动移除。原故障消费者没有被重启，保留了初始现场。

```sh
KAFKA_TEST_BROKERS=kafka:9092 go test -tags kafkaintegration ./internal/consumer -count=1 -v
```

此命令应在一次性 Kafka 的容器网络内执行，或使用能解析 broker advertised listener 的隔离测试环境。显式选择 `kafkaintegration` 却未提供 broker 时会失败。

原始日志包含第一轮 `partition-discovery-red.log`、`partition-discovery-green.log` 和最终 `cold-start-red.log`、`cold-start-green.log`。最终两种回归覆盖了主题晚于消费者启动与已有主题扩容。完整 Admin 自动建主题到摄取完成的冷启动闭环仍由下一次精确提交版本的整栈验收覆盖。

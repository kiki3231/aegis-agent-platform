# Kafka 冷启动与分区发现回归

## 故障证据

2026-12-27 的空库隔离栈中，Admin 成功将文档写入 `doc.ingest`，90 秒内仍未完成摄取。只读检查发现如下状态。

- Kafka group `verification-ingest` 为 `Stable`，有一个活跃成员，分配分区数量为零。
- `doc.ingest` 存在三个分区，其中分区 1 有一条消息。
- PostgreSQL 的 `ingest_inbox` 仍为空，摄取进程只有正常启动日志。
- Broker 在 16:45:31.044 UTC 收到自动创建主题请求，16:45:31.049 UTC 完成消费者分配，16:45:31.073 UTC 起才建立主题分区。

`kafka-go v0.4.49` 的 `ReaderConfig.WatchPartitionChanges` 默认关闭。首次分配早于主题创建时，消费者可以持续保留空分配。已有主题扩容后也会遗漏新增分区。

## 修复

为消费 Reader 启用 `WatchPartitionChanges`，沿用库的五秒轮询默认值。保留现有消费者组、起始 offset、同步提交与处理失败重试语义。新主题分区就绪或主题扩容后，消费者会重新分配并继续处理。

## 验证

新增配置回归测试，直接检查实际 Reader 配置。新增 `kafkaintegration` 标签的真实 Kafka 测试，先消费分区 0，再将同一主题扩容为两个分区，仅向新增分区 1 写入消息，要求 25 秒内收到。

| 检查 | 修改前 | 修改后 |
| --- | --- | --- |
| Reader 配置回归测试 | 失败，未启用分区监测 | 通过 |
| 真实 Kafka 新分区消息 | 25 秒超时失败 | 5.28 秒收到并通过 |
| `go test -race ./...` | 已有基线通过 | 通过 |
| `go vet ./...` | 已有基线通过 | 通过 |

本轮环境为 Go 1.26.4、Kafka 3.7.2、Docker 29.6.1，消费者测试二进制以 `GOOS=linux GOARCH=amd64 CGO_ENABLED=0` 构建，在隔离栈网络内运行。每次测试创建唯一主题与消费者组，测试结束删除该主题。临时测试容器带本轮资源标签，并使用 `--rm` 自动移除。原故障消费者没有被重启，保留了初始现场。

```sh
KAFKA_TEST_BROKERS=kafka:9092 go test -tags kafkaintegration ./internal/consumer -run TestRunnerDiscoversNewKafkaPartitions -count=1 -v
```

此命令应在一次性 Kafka 的容器网络内执行，或使用能解析 broker advertised listener 的隔离测试环境。显式选择 `kafkaintegration` 却未提供 broker 时会失败。

原始日志保存在本轮 evidence 目录的 `partition-discovery-red.log` 和 `partition-discovery-green.log`。该测试证明已分配消费者能够发现后续新增分区。完整 Admin 入队到摄取完成的冷启动闭环仍由最终精确提交版本的整栈验收覆盖。

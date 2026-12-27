# Supervisor、MCP 与接管

## Sub-features

单层委派、Worker 发布快照、MCP 动态目录与 echo、真实在线运行的 owner 失效及存活 Engine 恢复。

## How to get to it (user POV)

在“Agent 管理”发布 Worker 并创建 Supervisor，在“工具与 MCP”注册 Streamable HTTP 服务，再通过“对话调试”验证委派或 MCP 调用。引擎故障恢复由后台自动完成，用户可用原 requestId 续传。

## Driving it with HTTP driver

```powershell
python scripts/verification/drive.py --state $state --feature supervisor_mcp --feature failover
```

验证 Worker 的计算结果传回 Supervisor，版本快照保存 Worker 定义。MCP 注册经过 Outbox 和 etcd，再执行真实 MCP echo。故障流程先读取在线 run 的 Redis lease，确认属于 engine-a，然后只终止带本轮标签的 engine-a。engine-b 必须把同一 run 恢复到 SUCCEEDED，并取得至少为 2 的持久 fencing token。最后恢复 engine-a 并等待 ready。

## Gotchas

默认恢复扫描周期为 10 秒，不能把合成 orphan 视作真实 owner kill。这里的 RTO 仅适用于本机隔离环境与边界夹具。at-least-once 与 UNKNOWN 人工对账语义保持，不能推导出 exactly-once 或生产 SLA。

# Supervisor、MCP 与接管

## Sub-features

单层委派、Worker 发布快照、MCP 动态目录与 echo、真实在线运行的 owner 失效及存活 Engine 恢复。

## How to get to it (user POV)

在“Agent 管理”发布 Worker 并创建 Supervisor。管理员在“工具与 MCP”注册 stdio 服务，再通过“对话调试”验证委派或 MCP 调用。引擎故障恢复由后台自动完成，用户可用原 requestId 续传。

## Driving it with HTTP driver

```powershell
python scripts/verification/drive.py --state $state --feature supervisor_mcp --feature failover
```

验证 Worker 的计算结果传回 Supervisor，版本快照保存 Worker 定义。先通过公开 Admin API 注册隔离网络内的 HTTP MCP 服务，两台引擎都必须记录 SSRF 私网拒绝，且不能出现该服务的成功挂载记录。随后通过同一 API 注册 stdio 命令 `/app/mcp-demo -mode=stdio`。每个服务都核对指定聚合 ID 的 Outbox 发布及真实 etcd 配置，两台引擎都必须完成 tools/list，最后通过真实对话完成 MCP echo。stdio 可执行文件从本轮构建清单校验后只读挂载，Doctor 再核对两台引擎内文件的 SHA-256。

故障流程先读取在线 run 的 Redis lease，确认属于 engine-a，然后只终止带本轮标签的 engine-a。engine-b 必须把同一 run 恢复到 SUCCEEDED，并取得至少为 2 的持久 fencing token。最后恢复 engine-a 并等待 ready。

## Gotchas

默认恢复扫描周期为 10 秒，不能把合成 orphan 视作真实 owner kill。这里的 RTO 仅适用于本机隔离环境与边界夹具。at-least-once 与 UNKNOWN 人工对账语义保持，不能推导出 exactly-once 或生产 SLA。

HTTP MCP 的生产 SSRF 校验保持启用。隔离栈中的私网 DNS 应被拒绝，不能将其作为 HTTP 成功样本。HTTP transport 的协议兼容性由独立 Go 单元与契约测试覆盖，本流程的成功端到端样本使用受支持的 stdio transport。此流程没有验证公网 HTTP MCP 的完整链路。

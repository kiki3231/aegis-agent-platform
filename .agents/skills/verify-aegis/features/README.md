# Aegis 验收功能地图

| 用户功能 | Driver feature | 证据重点 |
| --- | --- | --- |
| [登录与权限](auth-rbac.md) | `auth_rbac`、`session_access` | 401、403、会话归属、无越权写入 |
| [Agent 版本与发布](agent-versioning.md) | `agent_versioning` | 并发版本连续、单一 published |
| [对话、恢复与人工确认](chat-hitl.md) | `chat_replay`、`confirmation`、`failures_cancel` | 工具观察、序号、历史幂等、拒绝与取消 |
| [知识入库与检索](knowledge.md) | `knowledge` | Kafka 到向量、来源引用、同 externalId 更新 |
| [Supervisor、MCP 与接管](supervisor-recovery.md) | `supervisor_mcp`、`failover` | 冻结 Worker、真实 MCP、真实 owner 失效与恢复 |
| [Redis 不可用与恢复](redis-unavailable.md) | 独立 `redis_probe.py --state` | 零 LLM、零 run、同容器恢复、新请求成功、旧请求不延迟执行 |

完整交付运行 Drive 的全部九个 feature，再执行独立 Redis 探针。单项通过仅证明该行覆盖的路径。浏览器操作补充 Console 控件、渲染与权限体验，不能替代持久化及并发验证。

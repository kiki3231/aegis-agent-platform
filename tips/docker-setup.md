# Docker 基础设施启动失败

## 现象

执行 `docker compose -f deploy/docker-compose.yml up -d` 时报错：

```
open //./pipe/dockerDesktopLinuxEngine: The system cannot find the file specified.
```

## 原因

Docker Desktop 未启动或未安装，Windows 下无法连接 Docker 引擎。

## 你需要做的

1. 启动 **Docker Desktop**，等待状态变为 Running。
2. 在项目根目录执行：
   ```powershell
   cd deploy
   docker compose up -d
   ```
3. 验证服务：
   ```powershell
   docker compose ps
   ```
   期望 postgres(5433)、redis(6380)、etcd(2379)、kafka(9094) 均为 healthy。

## 若不想用 Docker 手动建库

建表 SQL 已备份到项目根 `data/`：

| 文件 | 说明 |
|------|------|
| `init-core.sql` | **本机 pgAdmin 无 pgvector 时用这份** |
| `init.sql` | 完整版（需 pgvector） |
| `init-vector-addon.sql` | 先 core 后补向量 |

pgvector 报错见 [pgvector-setup.md](pgvector-setup.md)。

连接串对应 `agent-admin` 与 `agent-engine` 默认配置：

```
postgres://agent:agent123@localhost:5433/agent_platform?sslmode=disable
```

## 无 Docker 时的降级运行

- **Go 引擎**：可不依赖 PG/Redis/etcd，Mock LLM + 内存 ResultStore 即可跑通 gRPC 对话。
- **Java 管理后台**：需要 PostgreSQL 落库；无 PG 时 CRUD/会话接口不可用，但可仅测静态调试页。

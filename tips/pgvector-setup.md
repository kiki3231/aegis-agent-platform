# pgvector 扩展不可用

## 你遇到的错误

```
extension "vector" is not available
HINT: The extension must first be installed on the system where PostgreSQL is running.
```

## 原因

`data/init.sql` 第一行是 `CREATE EXTENSION vector`，这是 **pgvector** 插件提供的类型。

- **Docker 镜像** `pgvector/pgvector:pg16` 已内置，开箱即用。
- **本机 pgAdmin 连接的 PostgreSQL**（Windows 安装版、EnterpriseDB 等）默认**不带** pgvector，所以会报错。

阶段 1-4（Agent CRUD、对话、工具注册）**不需要** pgvector，只有阶段 6 RAG 向量检索才需要。

---

## 方案 A（推荐，立刻能跑）：用无向量版 SQL

在 pgAdmin 里对你建好的库（如 `agent_platform`）执行：

```
data/init-core.sql
```

然后可选执行演示数据：

```
data/seed-demo.sql
```

改 `agent-admin` 连接串（`application.yml`），端口/账号按你本机实际填写，例如本机默认 PG 多为 **5432**：

```yaml
spring:
  datasource:
    url: jdbc:postgresql://localhost:5432/agent_platform
    username: postgres        # 你的用户名
    password: 你的密码
```

---

## 方案 B：给本机 PostgreSQL 安装 pgvector

### 1. 确认 PostgreSQL 版本

pgAdmin 里执行：

```sql
SELECT version();
```

需与 pgvector 预编译包版本匹配（常见 PG 15/16/17）。

### 2. Windows 安装 pgvector

1. 打开 https://github.com/pgvector/pgvector/releases
2. 下载对应 **PostgreSQL 大版本 + Windows x64** 的预编译包（或按官方文档从源码编译）。
3. 将 `vector.dll` 放到 PostgreSQL 的 `lib` 目录，将 `vector.control`、`vector--*.sql` 放到 `share/extension` 目录。  
   典型路径示例：
   ```
   C:\Program Files\PostgreSQL\16\lib
   C:\Program Files\PostgreSQL\16\share\extension
   ```
4. **重启 PostgreSQL 服务**（服务管理器或 `services.msc` 里重启 `postgresql-x64-16`）。

### 3. 验证

```sql
CREATE EXTENSION vector;
SELECT extversion FROM pg_extension WHERE extname = 'vector';
```

成功后再执行完整版 `data/init.sql`，或若已跑过 `init-core.sql` 则执行 `data/init-vector-addon.sql`。

---

## 方案 C：用 Docker 自带 pgvector 的库

启动 Docker Desktop 后：

```powershell
cd deploy
docker compose up -d postgres
```

连接串（端口 **5433**，避免与本机 5432 冲突）：

```
jdbc:postgresql://localhost:5433/agent_platform
用户名 agent / 密码 agent123
```

`deploy/init.sql` 会在容器首次启动时自动执行（含 vector 扩展）。

---

## 文件对照

| 文件 | 何时用 |
|------|--------|
| `data/init-core.sql` | 本机 PG **无** pgvector，先跑通平台 |
| `data/init.sql` | 已有 pgvector 或 Docker pgvector 镜像 |
| `data/init-vector-addon.sql` | 先跑了 core，后来装好 pgvector 再补向量列 |
| `data/seed-demo.sql` | 插入演示 Agent |

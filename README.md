# Agent 编排平台

Go 调度引擎 + Java 管理后台，支持 ReAct 工具调用、MCP、多 Agent、RAG。

## 目录结构

```
agent-platform/
  agent-engine/     # Go 调度引擎
  agent-admin/      # Java 管理后台
  agent-ingest/     # 知识库入库 worker（阶段6）
  proto/            # gRPC 定义
  deploy/           # Docker Compose + init.sql
  data/             # 建表 SQL 备份（Docker 失败时手动执行）
  tips/             # 需用户自行处理的问题说明
```

## 快速启动

### 1. 基础设施（需 Docker Desktop 运行中）

```powershell
cd deploy
docker compose up -d
```

若失败见 [tips/docker-setup.md](tips/docker-setup.md)，建表 SQL 在 `data/init.sql`。

### 2. Go 引擎

```powershell
cd agent-engine
go run ./cmd
# gRPC :50051  metrics :9091
```

### 3. Java 管理后台

```powershell
cd agent-admin
mvn spring-boot:run
# HTTP :8080  调试页 http://localhost:8080/debug.html
```

### 4. 创建演示 Agent（需 PostgreSQL 已建表）

```powershell
# 创建 Agent
curl -X POST http://localhost:8080/api/v1/agents -H "Content-Type: application/json" -d "{\"name\":\"demo\",\"systemPrompt\":\"你是助手，可调用计算器。\",\"model\":\"deepseek-chat\",\"toolIds\":[1,2]}"

# 发布版本 1
curl -X POST http://localhost:8080/api/v1/agents/1/publish -H "Content-Type: application/json" -d "{\"version\":1}"
```

浏览器打开 http://localhost:8080/debug.html，输入 Agent ID=1，发送「帮我算 (2+3)*4」。

## 环境变量（Go 引擎）

| 变量 | 说明 | 默认 |
|------|------|------|
| `LLM_BASE_URL` | OpenAI 兼容 API 地址 | 空（Mock） |
| `LLM_API_KEY` | API Key | 空（Mock） |
| `LLM_MODEL` | 模型名 | deepseek-chat |
| `GRPC_ADDR` | gRPC 监听 | :50051 |
| `REDIS_ADDR` | Redis | localhost:6380 |
| `POSTGRES_DSN` | PG 连接串 | localhost:5433 |

## 当前进度

- [x] 阶段1：proto + Docker Compose + 双端脚手架
- [x] 阶段2：Go ReAct 循环 + 内置工具 + gRPC 流式
- [x] 阶段3：Java CRUD/版本 + SSE 桥接 + 调试页
- [x] 阶段4（部分）：etcd 工具注册 + HTTP 远程工具 API（审计落库待补）
- [ ] 阶段5-9：MCP/RAG/多Agent/沙箱/OTel

## 你需要手动完成的配置

见项目根 `tips/` 目录及各代码文件中 `TODO(用户手动填写)` 注释。

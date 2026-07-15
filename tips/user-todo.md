# 启动前检查清单（需你手动完成）

## 1. Docker Desktop

- 启动 Docker Desktop
- 执行 `cd deploy && docker compose up -d`
- 失败说明见 [docker-setup.md](docker-setup.md)

## 2. 数据库

若 Docker 自动建表失败，手动执行项目根 `data/init.sql`（需 PostgreSQL 16 + pgvector）。

可选：执行 `data/seed-demo.sql` 插入演示 Agent。

## 3. LLM API Key（Go 引擎）

在启动 `agent-engine` 前设置环境变量（PowerShell 示例）：

```powershell
$env:LLM_BASE_URL = "https://api.deepseek.com/v1"   # 或通义/OpenAI 兼容地址
$env:LLM_API_KEY   = "你的Key"
$env:LLM_MODEL     = "deepseek-chat"
```

未配置时使用 **Mock LLM**（能演示工具调用流程，但回答是模拟的）。

配置位置代码注释：
- `agent-engine/internal/config/config.go`
- `agent-engine/cmd/main.go`

## 4. 启动顺序

```powershell
# 终端1：Go 引擎
cd agent-engine
go run ./cmd

# 终端2：Java 后台（需 PG 已就绪）
cd agent-admin
mvn spring-boot:run
```

## 5. 创建并发布 Agent

若未执行 seed-demo.sql：

```powershell
curl -X POST http://localhost:8080/api/v1/agents -H "Content-Type: application/json" -d "{\"name\":\"demo\",\"systemPrompt\":\"你是助手，可调用计算器。\",\"model\":\"deepseek-chat\",\"toolIds\":[1,2]}"
curl -X POST http://localhost:8080/api/v1/agents/1/publish -H "Content-Type: application/json" -d "{\"version\":1}"
```

## 6. 验证

浏览器打开 http://localhost:8080/debug.html ，Agent ID=1，发送「帮我算 (2+3)*4」。

期望事件流：`tool_call` → `tool_result` → `token` → `done`。

## 7. 其他待接入（后续阶段）

| 项 | 阶段 | 说明 |
|----|------|------|
| 嵌入模型 API | 6 | RAG 向量化，`EMBED_BASE_URL` / `EMBED_API_KEY` |
| rerank API | 6 | 重排模型 Key，可选 |
| MCP 凭证 | 5 | 飞书/GitHub 等，或先用 `examples/mcp-server-demo` |
| 知识库文档 | 6 | 上传 PDF/Word 测试 |
| EvalOps OTLP | 9 | 项目三观测平台上报地址 |
| Docker 沙箱 | 8 | 代码执行工具需本机 Docker |

## 8. 已知问题文档

- [docker-setup.md](docker-setup.md) — Docker 未启动
- [maven-proto.md](maven-proto.md) — 中文路径下 proto 生成

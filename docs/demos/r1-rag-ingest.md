# R1 演示：Markdown 入库 → 检索 → 带引用回答

> 打通 Admin 上传 → Kafka `doc.ingest` → `agent-ingest` → pgvector → Chat `rag_search`。  
> **仅支持 Markdown**（PDF/Word 延期）。无真实 Embedding Key 时 ingest / Engine 使用同一套确定性 Mock 向量，只能验证链路，**不得**写成生产 Recall。

## 前置

1. Compose 已启动（含 `ingest`）：`docker compose -f deploy/docker-compose.yml up -d`
2. `agent-admin` 在本机 `:8080`（`KAFKA_BROKERS=localhost:9094`）
3. Engine 可连同一 PostgreSQL；未配 `EMBED_API_KEY` 时查询向量为 Mock
4. Dev JWT：`developer` / `developer`（见 `.env.example`）

确认 ingest 健康：

```powershell
Invoke-WebRequest http://localhost:9093/healthz
```

应返回 `ok`。

## 1. 换票

```powershell
$login = Invoke-RestMethod -Uri http://localhost:8080/api/v1/auth/token -Method POST `
  -ContentType 'application/json' `
  -Body '{"username":"developer","password":"developer"}'
$token = $login.access_token
$headers = @{ Authorization = "Bearer $token"; 'Content-Type' = 'application/json' }
```

## 2. 创建知识库并上传 Markdown

正文使用仓库内夹具 [`fixtures/r1-lease.md`](./fixtures/r1-lease.md)（含可检索的专有表述 `AEGIS_LEASE_FAIL_CLOSED`）。

```powershell
$kb = Invoke-RestMethod -Uri http://localhost:8080/api/v1/knowledge-bases -Method POST `
  -Headers $headers -Body '{"name":"r1-demo-kb"}'
$kbId = $kb.id
$content = Get-Content -Raw -Encoding utf8 docs/demos/fixtures/r1-lease.md
$body = @{
  title = 'lease-fail-closed'
  source = 'docs/demos/fixtures/r1-lease.md'
  contentType = 'markdown'
  externalId = 'r1-lease-v1'
  content = $content
} | ConvertTo-Json -Compress
$doc = Invoke-RestMethod -Uri "http://localhost:8080/api/v1/knowledge-bases/$kbId/documents" `
  -Method POST -Headers $headers -Body $body
$docId = $doc.id
```

轮询至 `status=done`（ingest 切片 + 写向量）：

```powershell
for ($i = 0; $i -lt 30; $i++) {
  $d = Invoke-RestMethod -Uri "http://localhost:8080/api/v1/knowledge-bases/$kbId/documents/$docId" -Headers $headers
  if ($d.status -eq 'done') { $d.status; break }
  Start-Sleep -Seconds 1
}
```

若一直 `pending`：查 `ap-ingest` 日志与 Kafka `doc.ingest`；Admin 返回 503 表示 Kafka 不可达，文档已落库，可用同一 `externalId` 重试。

## 3. 把知识库挂到 Agent 并发布

对已有 Agent（示例 id=1）新建版本，写入 `kbIds`，再以 **ADMIN** 发布（`developer` 不能 publish）：

```powershell
$adminLogin = Invoke-RestMethod -Uri http://localhost:8080/api/v1/auth/token -Method POST `
  -ContentType 'application/json' -Body '{"username":"admin","password":"admin"}'
$adminH = @{ Authorization = "Bearer $($adminLogin.access_token)"; 'Content-Type' = 'application/json' }

$ver = Invoke-RestMethod -Uri http://localhost:8080/api/v1/agents/1 -Method PUT -Headers $headers -Body (@{
  systemPrompt = '你是助手。涉及租约/锁策略时必须调用 rag_search，并在回答中保留来源标题。'
  model = 'deepseek-chat'
  temperature = 0.2
  toolIds = @(1,2,3)
  kbIds = @($kbId)
  mode = 'single'
  maxIterations = 8
} | ConvertTo-Json -Compress)

Invoke-RestMethod -Uri "http://localhost:8080/api/v1/agents/1/publish" -Method POST `
  -Headers $adminH -Body (@{ version = $ver.version } | ConvertTo-Json)
```

`kb_ids` 非空时 Engine 会自动注入内置 `rag_search`。

## 4. 提问（期望检索 + 引用）

对 `http://localhost:8080/debug.html` 或 `POST /api/v1/chat` 发送：

> 平台在 Redis 租约不可用时怎么处理？请引用知识库。关键词 AEGIS_LEASE_FAIL_CLOSED。

预期（真实 LLM）：出现 `tool_call` / `tool_result`（`rag_search`），最终回答提到 fail-closed，且工具结果 JSON 含 `title` / `source`。

Mock LLM：会走工具调用骨架，**不保证**自然语言引用完整；仍应能在 `tool_result` 里看到夹具切片。这只证明入库→检索连通，不是质量指标。

## 5. HITL 附带（R1-1）

若工具 `requires_confirmation=true`，SSE 会下发 `confirm_request`。调试页提供批准/拒绝；或：

```http
POST /api/v1/chat/confirm
{"sessionId":"...","callId":"...","approved":true,"reason":""}

POST /api/v1/sessions/{sessionId}/cancel
```

角色：DEVELOPER 及以上。

## 不可宣称

- 生产 Recall@5 / 检索 p95
- PDF/Word 解析
- exactly-once 入库（Inbox 只保证 at-least-once 不重复 chunk）

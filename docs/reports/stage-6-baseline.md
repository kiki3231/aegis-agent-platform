# 阶段 6 基线验证记录

**验证日期：** 2026-07-24

**验证平台：** Windows 11 / PowerShell

**阶段分支：** `feat/stage-6-rag` → PR [#19](https://github.com/kiki3231/aegis-agent-platform/pull/19)

**工作树：** `.worktrees/phase-6-rag`

## 本阶段交付（四批）

### 第一批：入库骨架

1. 新建 `agent-ingest`（`github.com/agent-platform/agent-ingest`）
2. Kafka 消费 `doc.ingest`（at-least-once：处理成功后再 Commit）
3. `ingest_inbox` 幂等；`DOC_CHUNKED` Outbox；`(doc_id, chunk_index)` 唯一
4. Markdown 标题感知切片（PDF/Word **未做**）

### 第二批：Embedding → pgvector

5. OpenAI 兼容 Embedding + Mock 降级（仅联调）
6. 事务外写 `kb_chunks.embedding`；文档状态 `chunked`→`done`
7. Inbox DONE 后空向量可重放回填

### 第三批：混合检索

8. Engine `internal/rag`：向量 + 全文 + RRF + citation
9. 内置工具 `rag_search`；Agent `kb_ids` 非空时自动注入
10. OTel 真实 `rag.search` span（替换占位语义）

### 第四批：固定评估夹具

11. 100 条 `queries.jsonl` + 100 条 `corpus.jsonl`
12. `internal/rag/eval` + `cmd/rag-eval`（Recall@5 / MRR / 拒答率）
13. 说明见 `docs/reports/stage-6-rag-eval-fixture.md`

## 验证结果

### Go Engine

```powershell
Set-Location agent-engine
gofmt -l .
go vet ./...
go test ./...
go build ./cmd/
go build ./cmd/rag-eval/
```

结果：退出码 0。

### Go Ingest

```powershell
Set-Location agent-ingest
gofmt -l .
go vet ./...
go test ./...
go build ./cmd/
```

结果：退出码 0。

### Compose

```powershell
docker compose -f deploy/docker-compose.yml config --quiet
```

结果：通过。

### 离线评估夹具（Mock Embedding，非生产）

```text
n=100  recall_at_5≈0.72  mrr≈0.25  abstain_rate=0
```

**仅验证脚手架**；低于目标 0.80，且非真实 Embedding/语料 → **不得宣称达标**。

## 验收锚点对照

| 锚点 | 证据层级 | 说明 |
| --- | --- | --- |
| 重复 Kafka 消息不重复生成 chunk | **代码 + 单测** | Inbox `message_id`；Pipeline 去重单测 |
| 10 万 chunk 检索 p95 &lt; 300ms | **未测** | 禁止宣称 |
| Recall@5 ≥ 0.80 | **未达生产证据** | 仅有离线夹具 ≈0.72（Mock） |

## 已知缺口 / 不可宣称

1. PDF/Word 解析未做。
2. Admin → Kafka `doc.ingest` 生产端未做。
3. Compose 未挂 `agent-ingest` 服务。
4. **未实测** 10 万 chunk 检索 p95。
5. **未宣称** 生产 Recall@5≥0.80（夹具分数不可写进简历达标）。
6. **未实测** 30s RTO / 500 并发（历史缺口延续）。
7. 保留自研 ReAct；at-least-once；Redis fail-closed；UNKNOWN 禁盲目重试；不承诺 exactly-once。

## 结论

阶段 6 **RAG 混合检索 MVP** 可标记为：入库 + Embedding + 混合检索 + 固定评估脚手架 **代码与自动化测试完成**。生产检索 SLA / Recall 达标仍属后续缺口。

**简历可用表述（有证据）：** Kafka `doc.ingest` 入库 Worker（Inbox 防重）；Markdown 切片；Embedding 写 pgvector；Engine `rag_search` 向量+全文+RRF 与来源引用；100 条固定评估集与离线跑分工具。

**不可写：** 已测 p95&lt;300ms、生产 Recall@5≥0.80、exactly-once、30s RTO、500 并发。

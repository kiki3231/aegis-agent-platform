# 阶段 6 RAG 评估夹具说明

**日期：** 2026-07-24  
**分支：** `feat/stage-6-rag`  
**范围：** 固定评估集 + 离线评估脚手架（第四批）

## 交付物

| 路径 | 说明 |
| --- | --- |
| `agent-engine/testdata/rag_eval/corpus.jsonl` | 100 条固定切片 |
| `agent-engine/testdata/rag_eval/queries.jsonl` | 100 条固定问句（每条 1 个 gold chunk） |
| `agent-engine/internal/rag/eval` | Recall@5 / MRR / 拒答率计算与 Runner |
| `agent-engine/cmd/rag-eval` | 离线跑分入口 |

## 如何跑

```powershell
Set-Location agent-engine
go test ./internal/rag/eval/ -v -count=1
go run ./cmd/rag-eval testdata/rag_eval
```

## 离线夹具一次跑分（Mock Embedding，非生产）

```json
{
  "n": 100,
  "recall_at_5": 0.72,
  "mrr": 0.25,
  "abstain_rate": 0
}
```

说明：分数仅验证脚手架与混合检索链路；**低于**目标 0.80，且使用合成语料 + Mock 向量，**不得**写成「Recall@5≥0.80 已达标」。

## 明确不宣称

1. **未做** 10 万 chunk 检索 p95 压测 → 不写「p95&lt;300ms」。
2. 夹具 Recall@5 **不等于** 生产达标。
3. PDF/Word、Admin→Kafka、Compose ingest 服务仍未做。
4. 无 30s RTO / 500 并发实测。

生产达标需：真实 Embedding、真实语料入库、评估报告归档后再更新简历表述。

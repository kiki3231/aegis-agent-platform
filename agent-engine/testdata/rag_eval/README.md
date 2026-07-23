# RAG 固定评估集（阶段 6）

- corpus.jsonl：100 条固定切片语料（20 主题 × 5 切片）
- queries.jsonl：100 条固定问句，每条对应 1 个 gold chunk_id
- 用途：离线跑 Recall@5 / MRR / 拒答率脚手架
- **不是**生产 10 万 chunk 压测集；**不得**把夹具分数写成简历「Recall@5≥0.80 已达标」

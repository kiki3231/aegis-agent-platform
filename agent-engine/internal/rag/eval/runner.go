package eval

import (
	"context"
	"fmt"

	"github.com/agent-platform/agent-engine/internal/rag"
)

// Runner 在给定 Store/Embedder 上跑固定评估集。
type Runner struct {
	Service *rag.Service
	KBIDs   []int64
	TopK    int
}

// Run 返回汇总指标与逐条明细（明细仅用于调试，不作为对外宣称依据）。
func (r *Runner) Run(ctx context.Context, cases []Case) (Metrics, []CaseResult, error) {
	if r.Service == nil {
		return Metrics{}, nil, fmt.Errorf("service required")
	}
	topK := r.TopK
	if topK <= 0 {
		topK = 5
	}
	kbIDs := r.KBIDs
	if len(kbIDs) == 0 {
		kbIDs = []int64{1}
	}

	var (
		sumR, sumM float64
		hits, abs  int
		details    []CaseResult
	)
	for _, c := range cases {
		hitsList, err := r.Service.Search(ctx, rag.Query{
			Text:  c.Query,
			KBIDs: kbIDs,
			TopK:  topK,
		})
		if err != nil {
			return Metrics{}, nil, fmt.Errorf("case %s: %w", c.ID, err)
		}
		ids := make([]int64, len(hitsList))
		for i, h := range hitsList {
			ids[i] = h.ChunkID
		}
		rec := RecallAtK(ids, c.GoldChunkIDs, topK)
		mrr := MRR(ids, c.GoldChunkIDs)
		abstain := len(ids) == 0
		if abstain {
			abs++
		}
		if rec > 0 {
			hits++
		}
		sumR += rec
		sumM += mrr
		details = append(details, CaseResult{
			ID: c.ID, Recall: rec, MRR: mrr, Abstain: abstain, Ranked: ids,
		})
	}
	n := len(cases)
	if n == 0 {
		return Metrics{}, details, nil
	}
	return Metrics{
		N:            n,
		RecallAt5:    sumR / float64(n),
		MRR:          sumM / float64(n),
		AbstainRate:  float64(abs) / float64(n),
		HitCount:     hits,
		AbstainCount: abs,
	}, details, nil
}

// CaseResult 单条结果。
type CaseResult struct {
	ID      string  `json:"id"`
	Recall  float64 `json:"recall"`
	MRR     float64 `json:"mrr"`
	Abstain bool    `json:"abstain"`
	Ranked  []int64 `json:"ranked_chunk_ids"`
}

// IndexCorpus 将固定语料写入 MemoryStore（向量用 Embedder 生成）。
func IndexCorpus(ctx context.Context, store *rag.MemoryStore, emb rag.Embedder, docs []CorpusDoc) error {
	for _, d := range docs {
		vecs, err := emb.Embed(ctx, []string{d.Content})
		if err != nil {
			return err
		}
		store.Add(rag.Hit{
			ChunkID:    d.ChunkID,
			DocID:      d.DocID,
			KBID:       d.KBID,
			ChunkIndex: d.ChunkIndex,
			Title:      d.Title,
			Source:     d.Source,
			Content:    d.Content,
		}, vecs[0])
	}
	return nil
}

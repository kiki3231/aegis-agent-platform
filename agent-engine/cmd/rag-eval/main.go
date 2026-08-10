package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/agent-platform/agent-engine/internal/rag"
	"github.com/agent-platform/agent-engine/internal/rag/eval"
)

// 离线夹具评估入口（非生产压测）：
//
//	go run ./cmd/rag-eval -dir testdata/rag_eval
//
// 输出 Recall@5 / MRR / 拒答率；禁止把夹具分数当作生产达标结论对外宣称。
func main() {
	dir := "testdata/rag_eval"
	if len(os.Args) > 1 {
		dir = os.Args[1]
	}
	cases, err := eval.LoadCasesJSONL(filepath.Join(dir, "queries.jsonl"))
	must(err)
	docs, err := eval.LoadCorpusJSONL(filepath.Join(dir, "corpus.jsonl"))
	must(err)

	store := rag.NewMemoryStore()
	emb := rag.NewMockEmbedder(32)
	must(eval.IndexCorpus(context.Background(), store, emb, docs))
	svc := &rag.Service{Store: store, Embedder: emb}
	m, _, err := (&eval.Runner{Service: svc, KBIDs: []int64{1}, TopK: 5}).Run(context.Background(), cases)
	must(err)

	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(m)
	fmt.Fprintln(os.Stderr, "NOTE: offline fixture metrics only; do not claim production Recall@5/p95 from this run.")
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

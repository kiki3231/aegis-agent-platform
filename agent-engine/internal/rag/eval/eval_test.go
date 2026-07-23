package eval

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/agent-platform/agent-engine/internal/rag"
)

func testdataDir(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("caller")
	}
	// internal/rag/eval -> ../../../testdata/rag_eval
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", "..", "testdata", "rag_eval"))
}

func TestOfflineFixtureEval_Harness(t *testing.T) {
	dir := testdataDir(t)
	cases, err := LoadCasesJSONL(filepath.Join(dir, "queries.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	docs, err := LoadCorpusJSONL(filepath.Join(dir, "corpus.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) != 100 || len(docs) != 100 {
		t.Fatalf("want 100/100, got cases=%d docs=%d", len(cases), len(docs))
	}

	store := rag.NewMemoryStore()
	emb := rag.NewMockEmbedder(32)
	if err := IndexCorpus(context.Background(), store, emb, docs); err != nil {
		t.Fatal(err)
	}
	svc := &rag.Service{Store: store, Embedder: emb}
	m, _, err := (&Runner{Service: svc, KBIDs: []int64{1}, TopK: 5}).Run(context.Background(), cases)
	if err != nil {
		t.Fatal(err)
	}

	// 夹具不变量：指标落在 [0,1]，样本量 100。
	// 不在此断言 Recall@5>=0.80（那是生产目标，需真实 Embedding + 报告证据）。
	if m.N != 100 {
		t.Fatalf("n=%d", m.N)
	}
	if m.RecallAt5 < 0 || m.RecallAt5 > 1 || m.MRR < 0 || m.MRR > 1 {
		t.Fatalf("metrics out of range: %+v", m)
	}

	raw, _ := json.MarshalIndent(m, "", "  ")
	t.Logf("offline fixture metrics (NOT a production claim):\n%s", raw)

	// 夹具语料含唯一 FACT_ 令牌，全文路应能命中大部分；若全 0 说明检索链路坏了。
	if m.RecallAt5 == 0 {
		t.Fatal("fixture Recall@5 is 0 — hybrid/FTS path likely broken")
	}

	outDir := filepath.Join(dir, "last_run")
	_ = os.MkdirAll(outDir, 0o755)
	_ = os.WriteFile(filepath.Join(outDir, "metrics.json"), raw, 0o644)
}

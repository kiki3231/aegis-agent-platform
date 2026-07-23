package eval

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// Case 单条评估样本。
type Case struct {
	ID           string  `json:"id"`
	Query        string  `json:"query"`
	GoldChunkIDs []int64 `json:"gold_chunk_ids"`
	AllowAbstain bool    `json:"allow_abstain,omitempty"`
	Notes        string  `json:"notes,omitempty"`
}

// CorpusDoc 固定语料中的一篇文档切片。
type CorpusDoc struct {
	ChunkID    int64  `json:"chunk_id"`
	DocID      int64  `json:"doc_id"`
	KBID       int64  `json:"kb_id"`
	ChunkIndex int    `json:"chunk_index"`
	Title      string `json:"title"`
	Source     string `json:"source"`
	Content    string `json:"content"`
}

// Metrics 一次评估汇总（离线夹具结果，不等于生产验收宣称）。
type Metrics struct {
	N            int     `json:"n"`
	RecallAt5    float64 `json:"recall_at_5"`
	MRR          float64 `json:"mrr"`
	AbstainRate  float64 `json:"abstain_rate"`
	HitCount     int     `json:"hit_count"`
	AbstainCount int     `json:"abstain_count"`
}

// LoadCasesJSONL 从 JSONL 加载评估集。
func LoadCasesJSONL(path string) ([]Case, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Case
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		var c Case
		if err := json.Unmarshal([]byte(line), &c); err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, lineNo, err)
		}
		if c.ID == "" || c.Query == "" || len(c.GoldChunkIDs) == 0 {
			return nil, fmt.Errorf("%s:%d: id/query/gold_chunk_ids required", path, lineNo)
		}
		out = append(out, c)
	}
	return out, sc.Err()
}

// LoadCorpusJSONL 加载固定语料。
func LoadCorpusJSONL(path string) ([]CorpusDoc, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []CorpusDoc
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		var d CorpusDoc
		if err := json.Unmarshal([]byte(line), &d); err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, lineNo, err)
		}
		if d.ChunkID == 0 || d.Content == "" {
			return nil, fmt.Errorf("%s:%d: chunk_id/content required", path, lineNo)
		}
		out = append(out, d)
	}
	return out, sc.Err()
}

// RecallAtK 任一 gold 出现在 top-k 即为命中。
func RecallAtK(rankedIDs []int64, gold []int64, k int) float64 {
	if len(gold) == 0 {
		return 0
	}
	if k > len(rankedIDs) {
		k = len(rankedIDs)
	}
	set := map[int64]bool{}
	for _, id := range gold {
		set[id] = true
	}
	for i := 0; i < k; i++ {
		if set[rankedIDs[i]] {
			return 1
		}
	}
	return 0
}

// MRR 第一个 gold 命中位置的倒数；未命中为 0。
func MRR(rankedIDs []int64, gold []int64) float64 {
	set := map[int64]bool{}
	for _, id := range gold {
		set[id] = true
	}
	for i, id := range rankedIDs {
		if set[id] {
			return 1.0 / float64(i+1)
		}
	}
	return 0
}

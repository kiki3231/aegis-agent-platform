package rag

import "sort"

// Ranked 单路检索有序列表中的一条。
type Ranked struct {
	Key   string  // 稳定去重键，如 chunk_id
	Score float64 // 原始分（可选，融合时主要用名次）
	Hit   Hit
}

// Hit 检索命中 + 来源引用字段。
type Hit struct {
	ChunkID    int64   `json:"chunk_id"`
	DocID      int64   `json:"doc_id"`
	KBID       int64   `json:"kb_id"`
	ChunkIndex int     `json:"chunk_index"`
	Title      string  `json:"title"`
	Source     string  `json:"source"`
	Content    string  `json:"content"`
	Score      float64 `json:"score"` // RRF 融合分
	Citation   string  `json:"citation"`
}

// FuseRRF 倒数排名融合。k 常用 60；lists 为多路有序结果。
func FuseRRF(lists [][]Ranked, k int, topN int) []Hit {
	if k <= 0 {
		k = 60
	}
	if topN <= 0 {
		topN = 5
	}
	type agg struct {
		score float64
		hit   Hit
	}
	n := 0
	for _, list := range lists {
		n += len(list)
	}
	m := make(map[string]*agg, n)
	for _, list := range lists {
		for rank, item := range list {
			if item.Key == "" {
				continue
			}
			a, ok := m[item.Key]
			if !ok {
				h := item.Hit
				a = &agg{hit: h}
				m[item.Key] = a
			}
			a.score += 1.0 / float64(k+rank+1)
		}
	}
	out := make([]Hit, 0, len(m))
	for _, a := range m {
		h := a.hit
		h.Score = a.score
		h.Citation = formatCitation(h)
		out = append(out, h)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score == out[j].Score {
			return out[i].ChunkID < out[j].ChunkID
		}
		return out[i].Score > out[j].Score
	})
	if len(out) > topN {
		out = out[:topN]
	}
	return out
}

func formatCitation(h Hit) string {
	title := h.Title
	if title == "" {
		title = "untitled"
	}
	if h.Source != "" {
		return title + " (" + h.Source + ")#" + itoa(h.ChunkIndex)
	}
	return title + "#" + itoa(h.ChunkIndex)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [16]byte
	i := len(b)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

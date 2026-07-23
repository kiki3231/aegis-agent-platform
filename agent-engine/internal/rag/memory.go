package rag

import (
	"context"
	"math"
	"sort"
	"strings"
	"sync"
)

// MemoryStore 进程内检索（单测 / 无 PG）。
type MemoryStore struct {
	mu    sync.RWMutex
	items []memItem
}

type memItem struct {
	hit Hit
	emb []float32
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{}
}

func (m *MemoryStore) Add(hit Hit, emb []float32) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.items = append(m.items, memItem{hit: hit, emb: emb})
}

func (m *MemoryStore) VectorSearch(_ context.Context, kbIDs []int64, embedding []float32, limit int) ([]Ranked, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	allow := kbSet(kbIDs)
	type scored struct {
		r Ranked
		s float64
	}
	var all []scored
	for _, it := range m.items {
		if !allow[it.hit.KBID] || len(it.emb) == 0 {
			continue
		}
		sim := cosine(embedding, it.emb)
		h := it.hit
		h.Score = sim
		all = append(all, scored{r: Ranked{Key: keyOf(h.ChunkID), Score: sim, Hit: h}, s: sim})
	}
	sort.Slice(all, func(i, j int) bool { return all[i].s > all[j].s })
	if len(all) > limit {
		all = all[:limit]
	}
	out := make([]Ranked, len(all))
	for i := range all {
		out[i] = all[i].r
	}
	return out, nil
}

func (m *MemoryStore) FullTextSearch(_ context.Context, kbIDs []int64, query string, limit int) ([]Ranked, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	allow := kbSet(kbIDs)
	q := strings.ToLower(strings.TrimSpace(query))
	terms := strings.Fields(q)
	type scored struct {
		r Ranked
		s float64
	}
	var all []scored
	for _, it := range m.items {
		if !allow[it.hit.KBID] {
			continue
		}
		text := strings.ToLower(it.hit.Content + " " + it.hit.Title)
		var s float64
		for _, t := range terms {
			if t != "" && strings.Contains(text, t) {
				s++
			}
		}
		if s == 0 {
			continue
		}
		h := it.hit
		h.Score = s
		all = append(all, scored{r: Ranked{Key: keyOf(h.ChunkID), Score: s, Hit: h}, s: s})
	}
	sort.Slice(all, func(i, j int) bool { return all[i].s > all[j].s })
	if len(all) > limit {
		all = all[:limit]
	}
	out := make([]Ranked, len(all))
	for i := range all {
		out[i] = all[i].r
	}
	return out, nil
}

func kbSet(ids []int64) map[int64]bool {
	m := make(map[int64]bool, len(ids))
	for _, id := range ids {
		m[id] = true
	}
	return m
}

func keyOf(id int64) string { return itoa(int(id)) }

func cosine(a, b []float32) float64 {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	var dot, na, nb float64
	for i := 0; i < n; i++ {
		dot += float64(a[i]) * float64(b[i])
		na += float64(a[i]) * float64(a[i])
		nb += float64(b[i]) * float64(b[i])
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}

package ingest

import (
	"context"
	"fmt"
	"sync"

	"github.com/agent-platform/agent-ingest/internal/chunk"
	"github.com/agent-platform/agent-ingest/internal/message"
	"github.com/agent-platform/agent-ingest/internal/store"
)

// MemoryProcessor 进程内 Inbox/文档/向量存储（单测）。
type MemoryProcessor struct {
	mu        sync.Mutex
	inbox     map[string]string
	docs      map[string]int64
	chunks    map[int64][]chunk.Chunk
	embeds    map[int64]map[int64][]float32
	outbox    int
	pub       int
	doneDoc   map[int64]bool
	nextDoc   int64
	nextChunk int64
}

func NewMemoryProcessor() *MemoryProcessor {
	return &MemoryProcessor{
		inbox:   make(map[string]string),
		docs:    make(map[string]int64),
		chunks:  make(map[int64][]chunk.Chunk),
		embeds:  make(map[int64]map[int64][]float32),
		doneDoc: make(map[int64]bool),
	}
}

func (m *MemoryProcessor) ProcessMarkdown(_ context.Context, _ string, _ []byte, msg *message.DocIngest, chunks []chunk.Chunk, _ int) (bool, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if st, ok := m.inbox[msg.MessageID]; ok && st == store.InboxDone {
		key := docKey(msg.KBID, msg.ExternalID)
		return true, m.docs[key], nil
	}

	m.inbox[msg.MessageID] = store.InboxProcessing
	key := docKey(msg.KBID, msg.ExternalID)
	docID, ok := m.docs[key]
	if !ok {
		m.nextDoc++
		docID = m.nextDoc
		m.docs[key] = docID
	}
	cp := make([]chunk.Chunk, len(chunks))
	copy(cp, chunks)
	for i := range cp {
		m.nextChunk++
		cp[i].ID = m.nextChunk
	}
	m.chunks[docID] = cp
	m.embeds[docID] = make(map[int64][]float32)
	m.doneDoc[docID] = false
	m.outbox++
	m.inbox[msg.MessageID] = store.InboxDone
	return false, docID, nil
}

func (m *MemoryProcessor) ChunksNeedingEmbed(_ context.Context, docID int64) ([]chunk.Chunk, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var need []chunk.Chunk
	emb := m.embeds[docID]
	for _, c := range m.chunks[docID] {
		if _, ok := emb[c.ID]; !ok {
			need = append(need, c)
		}
	}
	return need, nil
}

func (m *MemoryProcessor) WriteEmbeddings(_ context.Context, docID int64, vectors map[int64][]float32) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.embeds[docID] == nil {
		m.embeds[docID] = make(map[int64][]float32)
	}
	current := make(map[int64]bool, len(m.chunks[docID]))
	for _, c := range m.chunks[docID] {
		current[c.ID] = true
	}
	for id := range vectors {
		if !current[id] {
			return fmt.Errorf("stale chunk %d for document %d", id, docID)
		}
	}
	for id, v := range vectors {
		cp := make([]float32, len(v))
		copy(cp, v)
		m.embeds[docID][id] = cp
	}
	return nil
}

func (m *MemoryProcessor) CompleteDocument(_ context.Context, docID int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.chunks[docID]) == 0 || len(m.embeds[docID]) != len(m.chunks[docID]) {
		return fmt.Errorf("document %d has incomplete embeddings", docID)
	}
	if !m.doneDoc[docID] {
		m.pub++
	}
	m.doneDoc[docID] = true
	return nil
}

func (m *MemoryProcessor) ChunkCount(docID int64) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.chunks[docID])
}

func (m *MemoryProcessor) OutboxCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.outbox
}

func (m *MemoryProcessor) EmbedCount(docID int64) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.embeds[docID])
}

func (m *MemoryProcessor) PublishedCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.pub
}

func (m *MemoryProcessor) IsDone(docID int64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.doneDoc[docID]
}

func docKey(kbID int64, externalID string) string {
	return fmt.Sprintf("%d|%s", kbID, externalID)
}

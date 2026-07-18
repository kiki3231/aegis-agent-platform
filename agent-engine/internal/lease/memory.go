package lease

import (
	"context"
	"sync"
	"time"
)

// MemoryManager 进程内租约，仅用于单测。生产必须使用 RedisManager（fail-closed）。
type MemoryManager struct {
	mu     sync.Mutex
	leases map[string]memLease
	fences map[string]int64
}

type memLease struct {
	value     string
	expiresAt time.Time
}

func NewMemoryManager() *MemoryManager {
	return &MemoryManager{
		leases: make(map[string]memLease),
		fences: make(map[string]int64),
	}
}

func (m *MemoryManager) Ping(context.Context) error { return nil }

func (m *MemoryManager) Acquire(_ context.Context, runID, ownerID string, ttl time.Duration) (Handle, error) {
	if runID == "" || ownerID == "" {
		return Handle{}, ErrNotAcquired
	}
	if ttl <= 0 {
		ttl = 30 * time.Second
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	if cur, ok := m.leases[runID]; ok && cur.expiresAt.After(now) {
		return Handle{}, ErrNotAcquired
	}
	m.fences[runID]++
	token := m.fences[runID]
	h := Handle{RunID: runID, OwnerID: ownerID, Token: token, TTL: ttl}
	m.leases[runID] = memLease{value: h.Value(), expiresAt: now.Add(ttl)}
	return h, nil
}

func (m *MemoryManager) Renew(_ context.Context, h Handle) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.leases[h.RunID]
	if !ok || cur.value != h.Value() || !cur.expiresAt.After(time.Now()) {
		return ErrFenced
	}
	m.leases[h.RunID] = memLease{value: h.Value(), expiresAt: time.Now().Add(h.TTL)}
	return nil
}

func (m *MemoryManager) Release(_ context.Context, h Handle) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.leases[h.RunID]
	if ok && cur.value == h.Value() {
		delete(m.leases, h.RunID)
	}
	return nil
}

func (m *MemoryManager) Assert(_ context.Context, h Handle) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.leases[h.RunID]
	if !ok || cur.value != h.Value() || !cur.expiresAt.After(time.Now()) {
		return ErrFenced
	}
	return nil
}

// ExpireForTest 强制过期，便于测试接管。
func (m *MemoryManager) ExpireForTest(runID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if cur, ok := m.leases[runID]; ok {
		cur.expiresAt = time.Now().Add(-time.Second)
		m.leases[runID] = cur
	}
}

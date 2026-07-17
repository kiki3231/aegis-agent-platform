package runstore

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/agent-platform/agent-engine/internal/runstatus"
)

// MemoryStore 进程内实现，用于单测与 PG 不可用时的降级。
type MemoryStore struct {
	mu          sync.Mutex
	byID        map[string]*Run
	byRequestID map[string]string
	events      map[string][]Event
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		byID:        make(map[string]*Run),
		byRequestID: make(map[string]string),
		events:      make(map[string][]Event),
	}
}

func (s *MemoryStore) CreateOrGet(_ context.Context, p CreateParams) (*Run, bool, error) {
	if p.RequestID == "" {
		return nil, false, fmt.Errorf("request_id is required")
	}
	if p.ID == "" {
		return nil, false, fmt.Errorf("run id is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if id, ok := s.byRequestID[p.RequestID]; ok {
		r := cloneRun(s.byID[id])
		return r, false, nil
	}
	now := time.Now().UTC()
	r := &Run{
		ID:                 p.ID,
		RequestID:          p.RequestID,
		SessionID:          p.SessionID,
		AgentID:            p.AgentID,
		AgentVersion:       p.AgentVersion,
		Status:             runstatus.Pending,
		DefinitionSnapshot: append([]byte(nil), p.DefinitionSnapshot...),
		DefinitionHash:     p.DefinitionHash,
		UserMessage:        p.UserMessage,
		TraceID:            p.TraceID,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	s.byID[r.ID] = r
	s.byRequestID[r.RequestID] = r.ID
	return cloneRun(r), true, nil
}

func (s *MemoryStore) GetByRequestID(_ context.Context, requestID string) (*Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, ok := s.byRequestID[requestID]
	if !ok {
		return nil, ErrNotFound
	}
	return cloneRun(s.byID[id]), nil
}

func (s *MemoryStore) GetByID(_ context.Context, runID string) (*Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.byID[runID]
	if !ok {
		return nil, ErrNotFound
	}
	return cloneRun(r), nil
}

func (s *MemoryStore) UpdateStatus(_ context.Context, runID string, from, to runstatus.Status, errCode, errMsg string) error {
	if err := runstatus.Transition(from, to); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.byID[runID]
	if !ok {
		return ErrNotFound
	}
	if r.Status != from {
		return fmt.Errorf("status mismatch: have %s want %s", r.Status, from)
	}
	r.Status = to
	r.ErrorCode = errCode
	r.ErrorMessage = errMsg
	r.UpdatedAt = time.Now().UTC()
	return nil
}

func (s *MemoryStore) AppendEvent(_ context.Context, e Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.byID[e.RunID]
	if !ok {
		return ErrNotFound
	}
	list := s.events[e.RunID]
	for _, existing := range list {
		if existing.EventSeq == e.EventSeq {
			return nil // 幂等：相同序号视为已写入
		}
	}
	e.CreatedAt = time.Now().UTC()
	s.events[e.RunID] = append(list, e)
	if e.EventSeq > r.LastEventSeq {
		r.LastEventSeq = e.EventSeq
	}
	if e.RunStatus != "" {
		r.Status = e.RunStatus
	}
	r.UpdatedAt = time.Now().UTC()
	return nil
}

func (s *MemoryStore) ListEventsAfter(_ context.Context, runID string, afterSeq int64) ([]Event, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.byID[runID]; !ok {
		return nil, ErrNotFound
	}
	out := make([]Event, 0)
	for _, e := range s.events[runID] {
		if e.EventSeq > afterSeq {
			out = append(out, e)
		}
	}
	return out, nil
}

func cloneRun(r *Run) *Run {
	if r == nil {
		return nil
	}
	c := *r
	c.DefinitionSnapshot = append([]byte(nil), r.DefinitionSnapshot...)
	return &c
}

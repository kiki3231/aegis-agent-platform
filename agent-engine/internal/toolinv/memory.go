package toolinv

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"
)

// MemoryStore 进程内实现，供单测与 PG 不可用时降级审计。
type MemoryStore struct {
	mu     sync.Mutex
	byID   map[string]*Invocation
	byIdem map[string]string
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		byID:   make(map[string]*Invocation),
		byIdem: make(map[string]string),
	}
}

func (s *MemoryStore) Prepare(_ context.Context, p PrepareParams) (*Invocation, bool, error) {
	if p.ID == "" || p.RunID == "" || p.ToolName == "" {
		return nil, false, fmt.Errorf("id, run_id, tool_name required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if p.IdempotencyKey != "" {
		if id, ok := s.byIdem[p.IdempotencyKey]; ok {
			return cloneInv(s.byID[id]), false, nil
		}
	}
	now := time.Now().UTC()
	args := p.Arguments
	if len(args) == 0 {
		args = json.RawMessage(`{}`)
	}
	inv := &Invocation{
		ID:             p.ID,
		RunID:          p.RunID,
		ToolName:       p.ToolName,
		CallID:         p.CallID,
		Status:         Prepared,
		IdempotencyKey: p.IdempotencyKey,
		Arguments:      append(json.RawMessage(nil), args...),
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	s.byID[inv.ID] = inv
	if p.IdempotencyKey != "" {
		s.byIdem[p.IdempotencyKey] = inv.ID
	}
	return cloneInv(inv), true, nil
}

func (s *MemoryStore) UpdateStatus(_ context.Context, id string, from, to Status, resultDigest, resultBody, errMsg string) error {
	if err := ValidateTransition(from, to); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	inv, ok := s.byID[id]
	if !ok {
		return ErrNotFound
	}
	if inv.Status != from {
		return fmt.Errorf("%w: have %s want %s", ErrConflict, inv.Status, from)
	}
	inv.Status = to
	if resultDigest != "" {
		inv.ResultDigest = resultDigest
	}
	if resultBody != "" {
		inv.ResultBody = resultBody
	}
	if errMsg != "" {
		inv.ErrorMessage = errMsg
	}
	inv.UpdatedAt = time.Now().UTC()
	return nil
}

func (s *MemoryStore) ResetForRetry(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	inv, ok := s.byID[id]
	if !ok {
		return ErrNotFound
	}
	if inv.Status != Failed {
		return fmt.Errorf("%w: reset requires FAILED, have %s", ErrConflict, inv.Status)
	}
	inv.Status = Prepared
	inv.ResultDigest = ""
	inv.ResultBody = ""
	inv.ErrorMessage = ""
	inv.UpdatedAt = time.Now().UTC()
	return nil
}

func (s *MemoryStore) GetByID(_ context.Context, id string) (*Invocation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	inv, ok := s.byID[id]
	if !ok {
		return nil, ErrNotFound
	}
	return cloneInv(inv), nil
}

func (s *MemoryStore) GetByIdempotencyKey(_ context.Context, key string) (*Invocation, error) {
	if key == "" {
		return nil, ErrNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	id, ok := s.byIdem[key]
	if !ok {
		return nil, ErrNotFound
	}
	return cloneInv(s.byID[id]), nil
}

func cloneInv(inv *Invocation) *Invocation {
	if inv == nil {
		return nil
	}
	c := *inv
	c.Arguments = append(json.RawMessage(nil), inv.Arguments...)
	return &c
}

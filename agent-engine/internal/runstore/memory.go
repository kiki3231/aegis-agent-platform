package runstore

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/agent-platform/agent-engine/internal/runstatus"
)

// MemoryStore 进程内实现，用于单测与显式的无持久化运行。
type MemoryStore struct {
	mu          sync.Mutex
	byID        map[string]*Run
	byRequestID map[string]string
	events      map[string][]Event
	checkpoints map[string][]Checkpoint
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		byID:        make(map[string]*Run),
		byRequestID: make(map[string]string),
		events:      make(map[string][]Event),
		checkpoints: make(map[string][]Checkpoint),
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
	if _, exists := s.byID[p.ID]; exists {
		return nil, false, fmt.Errorf("run id already exists")
	}
	if p.InitialCheckpoint != nil && (p.InitialCheckpoint.Kind == "" || !json.Valid(p.InitialCheckpoint.Payload)) {
		return nil, false, fmt.Errorf("initial checkpoint requires a kind and valid JSON")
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
	if p.InitialCheckpoint != nil {
		s.checkpoints[r.ID] = []Checkpoint{{RunID: r.ID, CheckpointSeq: 1, Kind: p.InitialCheckpoint.Kind,
			Payload: append([]byte(nil), p.InitialCheckpoint.Payload...), CreatedAt: now}}
	}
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

func (s *MemoryStore) ClaimOwnership(_ context.Context, owner Ownership) (*Run, error) {
	if owner.RunID == "" || owner.Token <= 0 {
		return nil, fmt.Errorf("ownership requires a run id and positive token")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.byID[owner.RunID]
	if !ok {
		return nil, ErrNotFound
	}
	if runstatus.Terminal(r.Status) {
		return cloneRun(r), ErrTerminal
	}
	if owner.Token <= r.FencingToken {
		return nil, ErrFenced
	}
	r.FencingToken = owner.Token
	r.UpdatedAt = time.Now().UTC()
	return cloneRun(r), nil
}

func (s *MemoryStore) UpdateStatus(ctx context.Context, runID string, from, to runstatus.Status, errCode, errMsg string) error {
	return s.updateStatus(ctx, Ownership{RunID: runID}, from, to, errCode, errMsg)
}

func (s *MemoryStore) UpdateStatusOwned(ctx context.Context, owner Ownership, from, to runstatus.Status, errCode, errMsg string) error {
	if owner.Token <= 0 {
		return fmt.Errorf("owned status requires a positive token")
	}
	return s.updateStatus(ctx, owner, from, to, errCode, errMsg)
}

func (s *MemoryStore) updateStatus(_ context.Context, owner Ownership, from, to runstatus.Status, errCode, errMsg string) error {
	if err := runstatus.Transition(from, to); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.byID[owner.RunID]
	if !ok {
		return ErrNotFound
	}
	if r.FencingToken != owner.Token {
		return ErrFenced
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

func (s *MemoryStore) AppendEvent(ctx context.Context, e Event) error {
	return s.AppendEventsBatch(ctx, []Event{e})
}

func (s *MemoryStore) AppendEventsBatch(_ context.Context, events []Event) error {
	if err := validateEventBatch(events); err != nil {
		return err
	}
	if len(events) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	runID := events[0].RunID
	r, ok := s.byID[runID]
	if !ok {
		return ErrNotFound
	}
	if events[0].FencingToken != r.FencingToken {
		return ErrFenced
	}
	list := s.events[runID]
	existingSeqs := make(map[int64]struct{}, len(list))
	for _, existing := range list {
		existingSeqs[existing.EventSeq] = struct{}{}
	}
	now := time.Now().UTC()
	ordered := append([]Event(nil), events...)
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].EventSeq < ordered[j].EventSeq })
	previousSeq := r.LastEventSeq
	for _, e := range ordered {
		if _, dup := existingSeqs[e.EventSeq]; dup {
			continue
		}
		existingSeqs[e.EventSeq] = struct{}{}
		e.Data = append([]byte(nil), e.Data...)
		e.CreatedAt = now
		list = append(list, e)
		if e.EventSeq > r.LastEventSeq {
			r.LastEventSeq = e.EventSeq
		}
		if e.EventSeq > previousSeq && e.RunStatus != "" && !runstatus.Terminal(r.Status) {
			r.Status = e.RunStatus
		}
	}
	s.events[runID] = list
	r.UpdatedAt = now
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
			e.Data = append([]byte(nil), e.Data...)
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].EventSeq < out[j].EventSeq })
	return out, nil
}

func (s *MemoryStore) SaveCheckpoint(ctx context.Context, runID, kind string, payload []byte) (Checkpoint, error) {
	return s.saveCheckpoint(ctx, Ownership{RunID: runID}, kind, payload)
}

func (s *MemoryStore) SaveCheckpointOwned(ctx context.Context, owner Ownership, kind string, payload []byte) (Checkpoint, error) {
	if owner.Token <= 0 {
		return Checkpoint{}, fmt.Errorf("owned checkpoint requires a positive token")
	}
	return s.saveCheckpoint(ctx, owner, kind, payload)
}

func (s *MemoryStore) saveCheckpoint(_ context.Context, owner Ownership, kind string, payload []byte) (Checkpoint, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	runID := owner.RunID
	run, ok := s.byID[runID]
	if !ok {
		return Checkpoint{}, ErrNotFound
	}
	if run.FencingToken != owner.Token {
		return Checkpoint{}, ErrFenced
	}
	list := s.checkpoints[runID]
	var next int64 = 1
	if n := len(list); n > 0 {
		next = list[n-1].CheckpointSeq + 1
	}
	cp := Checkpoint{
		RunID:         runID,
		CheckpointSeq: next,
		Kind:          kind,
		Payload:       append([]byte(nil), payload...),
		CreatedAt:     time.Now().UTC(),
	}
	s.checkpoints[runID] = append(list, cp)
	cp.Payload = append([]byte(nil), cp.Payload...)
	return cp, nil
}

func (s *MemoryStore) LatestCheckpoint(_ context.Context, runID string) (*Checkpoint, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.byID[runID]; !ok {
		return nil, ErrNotFound
	}
	list := s.checkpoints[runID]
	if len(list) == 0 {
		return nil, ErrNotFound
	}
	cp := list[len(list)-1]
	cp.Payload = append([]byte(nil), cp.Payload...)
	return &cp, nil
}

func (s *MemoryStore) ListNonTerminalUpdatedBefore(_ context.Context, before time.Time) ([]Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Run, 0)
	for _, r := range s.byID {
		if runstatus.Terminal(r.Status) {
			continue
		}
		if r.UpdatedAt.Before(before) {
			out = append(out, *cloneRun(r))
			if len(out) >= 100 {
				break
			}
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

package agent

import (
	"context"
	"sync"
)

type sessionRegistration struct {
	cancel context.CancelFunc
}

type SessionManager struct {
	mu      sync.Mutex
	cancels map[string]*sessionRegistration
}

func NewSessionManager() *SessionManager {
	return &SessionManager{cancels: make(map[string]*sessionRegistration)}
}

func (m *SessionManager) Track(ctx context.Context, sessionID string) (context.Context, func()) {
	ctx, cancel := context.WithCancel(ctx)
	registration := &sessionRegistration{cancel: cancel}
	m.mu.Lock()
	m.cancels[sessionID] = registration
	m.mu.Unlock()
	return ctx, func() {
		m.mu.Lock()
		if m.cancels[sessionID] == registration {
			delete(m.cancels, sessionID)
		}
		m.mu.Unlock()
		cancel()
	}
}

func (m *SessionManager) Cancel(sessionID string) bool {
	m.mu.Lock()
	registration, ok := m.cancels[sessionID]
	m.mu.Unlock()
	if ok {
		registration.cancel()
	}
	return ok
}

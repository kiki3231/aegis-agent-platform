package health

import (
	"context"
	"encoding/json"
	"net/http"
	"sync/atomic"
	"time"
)

// Checker 就绪探针依赖。
type Checker interface {
	Ping(ctx context.Context) error
}

// Gate 控制 liveness/readiness，支持多个依赖探针（如 Redis + PostgreSQL）。
type Gate struct {
	ready    atomic.Bool
	checkers []namedChecker
}

type namedChecker struct {
	name    string
	checker Checker
}

func NewGate(checker Checker) *Gate {
	g := &Gate{}
	if checker != nil {
		g.checkers = append(g.checkers, namedChecker{name: "redis", checker: checker})
	}
	g.ready.Store(true)
	return g
}

// AddChecker 追加就绪依赖检查器（例如 PostgreSQL）。
func (g *Gate) AddChecker(name string, checker Checker) {
	if checker == nil {
		return
	}
	g.checkers = append(g.checkers, namedChecker{name: name, checker: checker})
}

func (g *Gate) SetReady(v bool) { g.ready.Store(v) }

func (g *Gate) Ready() bool { return g.ready.Load() }

func (g *Gate) Register(mux *http.ServeMux) {
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, r *http.Request) {
		if !g.ready.Load() {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "not_ready"})
			return
		}
		for _, nc := range g.checkers {
			ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
			err := nc.checker.Ping(ctx)
			cancel()
			if err != nil {
				writeJSON(w, http.StatusServiceUnavailable, map[string]string{
					"status":     "not_ready",
					"dependency": nc.name,
					"error":      err.Error(),
				})
				return
			}
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// Package recovery 扫描失联 run，标记 RECOVERING 以便其他实例接管。
package recovery

import (
	"context"
	"log/slog"
	"time"

	"github.com/agent-platform/agent-engine/internal/lease"
	"github.com/agent-platform/agent-engine/internal/runstatus"
	"github.com/agent-platform/agent-engine/internal/runstore"
)

// Scanner 周期性查找租约已释放的陈旧非终态 run。
type Scanner struct {
	Runs     runstore.Store
	Leases   lease.Manager
	OwnerID  string
	StaleAge time.Duration
	Interval time.Duration
	LeaseTTL time.Duration
}

// Run 阻塞直到 ctx 取消。
func (s *Scanner) Run(ctx context.Context) {
	if s.Interval <= 0 {
		s.Interval = 10 * time.Second
	}
	if s.StaleAge <= 0 {
		s.StaleAge = 30 * time.Second
	}
	if s.LeaseTTL <= 0 {
		s.LeaseTTL = 5 * time.Second
	}
	t := time.NewTicker(s.Interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.scanOnce(ctx)
		}
	}
}

func (s *Scanner) scanOnce(ctx context.Context) {
	if s.Leases == nil || s.Runs == nil {
		return
	}
	if err := s.Leases.Ping(ctx); err != nil {
		slog.Warn("recovery_scan_skip", "err", err)
		return
	}
	before := time.Now().UTC().Add(-s.StaleAge)
	runs, err := s.Runs.ListNonTerminalUpdatedBefore(ctx, before)
	if err != nil {
		slog.Warn("recovery_list_failed", "err", err)
		return
	}
	for _, r := range runs {
		if r.Status == runstatus.Recovering {
			continue
		}
		h, err := s.Leases.Acquire(ctx, r.ID, s.OwnerID+"-scanner", s.LeaseTTL)
		if err != nil {
			continue
		}
		from := r.Status
		if err := s.Runs.UpdateStatus(ctx, r.ID, from, runstatus.Recovering, "", "stale owner; marked by recovery scanner"); err != nil {
			slog.Warn("recovery_mark_failed", "run_id", r.ID, "from", from, "err", err)
		} else {
			slog.Info("recovery_marked", "run_id", r.ID, "request_id", r.RequestID, "from", from)
		}
		_ = s.Leases.Release(ctx, h)
	}
}

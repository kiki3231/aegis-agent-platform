// Package recovery 扫描失联 run，标记 RECOVERING 并由本实例正式续跑到终态。
package recovery

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/agent-platform/agent-engine/internal/lease"
	"github.com/agent-platform/agent-engine/internal/runstatus"
	"github.com/agent-platform/agent-engine/internal/runstore"
)

// Scanner 周期性查找租约已释放的陈旧非终态 run，标记后驱动 Resumer 续跑。
type Scanner struct {
	Runs     runstore.OwnedStore
	Leases   lease.Manager
	OwnerID  string
	StaleAge time.Duration
	Interval time.Duration
	LeaseTTL time.Duration
	// Resumer 非 nil 时，标记后持正式 lease 续跑；nil 时仅标记（测试/降级）。
	Resumer *Resumer

	inFlight sync.Map // runID -> struct{}
}

// Run 阻塞直到 ctx 取消；等待进行中的 resume 结束后返回。
func (s *Scanner) Run(ctx context.Context) {
	if s.Interval <= 0 {
		s.Interval = 10 * time.Second
	}
	if s.StaleAge <= 0 {
		s.StaleAge = 30 * time.Second
	}
	if s.LeaseTTL <= 0 {
		s.LeaseTTL = 30 * time.Second
	}
	var wg sync.WaitGroup
	t := time.NewTicker(s.Interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			wg.Wait()
			return
		case <-t.C:
			s.scanOnce(ctx, &wg)
		}
	}
}

func (s *Scanner) scanOnce(ctx context.Context, wg *sync.WaitGroup) {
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
	for i := range runs {
		r := runs[i]
		if _, loaded := s.inFlight.LoadOrStore(r.ID, struct{}{}); loaded {
			continue
		}
		h, err := s.Leases.Acquire(ctx, r.ID, s.OwnerID, s.LeaseTTL)
		if err != nil {
			s.inFlight.Delete(r.ID)
			continue
		}
		owner := runstore.Ownership{RunID: r.ID, Token: h.Token}
		fresh, err := s.Runs.ClaimOwnership(ctx, owner)
		if err != nil {
			slog.Warn("recovery_claim_failed", "run_id", r.ID, "err", err)
			_ = s.Leases.Release(ctx, h)
			s.inFlight.Delete(r.ID)
			continue
		}
		r = *fresh
		from := r.Status
		if from != runstatus.Recovering {
			if err := s.Runs.UpdateStatusOwned(ctx, owner, from, runstatus.Recovering, "", "stale owner; marked by recovery scanner"); err != nil {
				slog.Warn("recovery_mark_failed", "run_id", r.ID, "from", from, "err", err)
				_ = s.Leases.Release(ctx, h)
				s.inFlight.Delete(r.ID)
				continue
			}
			slog.Info("recovery_marked", "run_id", r.ID, "request_id", r.RequestID, "from", from)
			from = runstatus.Recovering
			r.Status = runstatus.Recovering
		}

		if s.Resumer == nil {
			_ = s.Leases.Release(ctx, h)
			s.inFlight.Delete(r.ID)
			continue
		}

		runCopy := r
		handle := h
		if wg != nil {
			wg.Add(1)
		}
		go func() {
			if wg != nil {
				defer wg.Done()
			}
			defer s.inFlight.Delete(runCopy.ID)
			defer func() { _ = s.Leases.Release(context.Background(), handle) }()

			execCtx, execCancel := context.WithCancel(ctx)
			defer execCancel()
			renewCtx, renewCancel := context.WithCancel(ctx)
			defer renewCancel()
			go s.renewLoop(renewCtx, handle, execCancel)

			if err := s.Resumer.resumeOwned(execCtx, &runCopy, handle); err != nil {
				slog.Warn("recovery_resume_err", "run_id", runCopy.ID, "err", err)
			}
		}()
	}
}

func (s *Scanner) renewLoop(ctx context.Context, h lease.Handle, onLost context.CancelFunc) {
	interval := h.TTL / 3
	if interval < time.Second {
		interval = time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := s.Leases.Renew(ctx, h); err != nil {
				slog.Warn("recovery_lease_renew_failed_cancelling", "run_id", h.RunID, "err", err)
				if onLost != nil {
					onLost()
				}
				return
			}
		}
	}
}

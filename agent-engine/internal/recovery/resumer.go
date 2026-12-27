package recovery

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"time"

	agentrt "github.com/agent-platform/agent-engine/internal/agent"
	"github.com/agent-platform/agent-engine/internal/lease"
	"github.com/agent-platform/agent-engine/internal/metrics"
	"github.com/agent-platform/agent-engine/internal/planner"
	"github.com/agent-platform/agent-engine/internal/runstatus"
	"github.com/agent-platform/agent-engine/internal/runstore"
)

// ParseDefinitionFunc 从 definition_snapshot 解析引擎侧 Agent 定义。
type ParseDefinitionFunc func(snapshot []byte) (*agentrt.Definition, error)

// Resumer 在无客户端参与时，凭正式 lease + checkpoint 将 RECOVERING run 跑到终态。
type Resumer struct {
	Runs            runstore.OwnedStore
	Leases          lease.Manager
	Runner          *agentrt.Runner
	ParseDefinition ParseDefinitionFunc
}

// Resume registers a held lease before loading execution state.
// The caller renews and releases the lease. Scanner uses its existing claim.
// 事件仅写库（无 stream）；客户端重连凭 resume_from_seq 取回。
func (r *Resumer) Resume(ctx context.Context, run *runstore.Run, leaseHandle lease.Handle) error {
	if r == nil || r.Runner == nil || r.Runs == nil || r.Leases == nil || r.ParseDefinition == nil || run == nil {
		return errors.New("recovery: resumer not configured")
	}
	if err := r.Leases.Assert(ctx, leaseHandle); err != nil {
		return err
	}
	fresh, err := r.Runs.ClaimOwnership(ctx, runstore.Ownership{RunID: run.ID, Token: leaseHandle.Token})
	if errors.Is(err, runstore.ErrTerminal) {
		return nil
	}
	if err != nil {
		return err
	}
	return r.resumeOwned(ctx, fresh, leaseHandle)
}

func (r *Resumer) resumeOwned(ctx context.Context, run *runstore.Run, leaseHandle lease.Handle) error {
	if err := r.Leases.Assert(ctx, leaseHandle); err != nil {
		metrics.RecoveryResumed.WithLabelValues("skipped").Inc()
		return err
	}
	owner := runstore.Ownership{RunID: run.ID, Token: leaseHandle.Token}

	from := run.Status
	if from != runstatus.Recovering && from != runstatus.Running {
		if err := r.Runs.UpdateStatusOwned(ctx, owner, from, runstatus.Recovering, "", "recovery resume takeover"); err != nil {
			return err
		} else {
			from = runstatus.Recovering
		}
	}
	if from == runstatus.Recovering {
		if err := r.Runs.UpdateStatusOwned(ctx, owner, runstatus.Recovering, runstatus.Running, "", ""); err != nil {
			return err
		}
	}

	def, err := r.ParseDefinition(run.DefinitionSnapshot)
	if err != nil {
		metrics.RecoveryResumed.WithLabelValues("error").Inc()
		_ = r.failRun(ctx, owner, "DEFINITION_INVALID", err.Error())
		return err
	}

	var resumeState *planner.ResumeState
	if cp, err := r.Runs.LatestCheckpoint(ctx, run.ID); err == nil {
		if rs, decErr := planner.DecodeResumeState(cp.Kind, cp.Payload); decErr == nil {
			resumeState = rs
			slog.Info("recovery_checkpoint_loaded", "run_id", run.ID, "kind", cp.Kind, "seq", cp.CheckpointSeq)
		}
	}

	latest, err := r.Runs.GetByID(ctx, run.ID)
	if err != nil {
		metrics.RecoveryResumed.WithLabelValues("error").Inc()
		return err
	}
	seq := latest.LastEventSeq

	checkpointSink := planner.CheckpointSinkFunc(func(c context.Context, kind string, payload []byte) error {
		if err := r.Leases.Assert(c, leaseHandle); err != nil {
			return err
		}
		_, err := r.Runs.SaveCheckpointOwned(c, owner, kind, payload)
		if errors.Is(err, runstore.ErrFenced) {
			return lease.ErrFenced
		}
		return err
	})
	assertOwnership := func(c context.Context) error {
		if err := r.Leases.Assert(c, leaseHandle); err != nil {
			return err
		}
		if err := runstore.AssertOwnership(c, r.Runs, owner); err != nil {
			if errors.Is(err, runstore.ErrFenced) {
				return lease.ErrFenced
			}
			return err
		}
		return nil
	}

	// 批量落库缓冲：恢复路径无实时客户端，将连续 TOKEN 合并为单事务批量写入，降低 PG 写放大
	var emitMu sync.Mutex
	pending := make([]runstore.Event, 0, 32)
	emitter := planner.EmitterFunc(func(c context.Context, e planner.Event) error {
		emitMu.Lock()
		defer emitMu.Unlock()
		seq++
		rs := runstatus.Running
		switch e.Type {
		case planner.EventDone:
			rs = runstatus.Succeeded
		case planner.EventError:
			rs = runstatus.Failed
		case planner.EventConfirmRequest:
			rs = runstatus.WaitingConfirm
		}
		pending = append(pending, runstore.Event{
			RunID:        run.ID,
			EventSeq:     seq,
			EventType:    string(e.Type),
			Data:         e.Data,
			AgentName:    e.AgentName,
			RunStatus:    rs,
			FencingToken: leaseHandle.Token,
		})
		if e.Type == planner.EventToken && len(pending) < 32 {
			return nil
		}
		if err := r.Leases.Assert(c, leaseHandle); err != nil {
			return err
		}
		if err := r.Runs.AppendEventsBatch(c, pending); err != nil {
			if errors.Is(err, runstore.ErrFenced) {
				return lease.ErrFenced
			}
			metrics.EventPersistFailed.Inc()
			slog.Error("recovery_event_persist_failed", "run_id", run.ID, "batch_size", len(pending), "err", err)
			return err
		}
		pending = pending[:0]
		return nil
	})

	extras := &agentrt.RunExtras{
		Checkpoints:     checkpointSink,
		Resume:          resumeState,
		FencingToken:    leaseHandle.Token,
		RunID:           run.ID,
		AssertOwnership: assertOwnership,
	}

	slog.Info("recovery_resume_start", "run_id", run.ID, "request_id", run.RequestID, "owner", leaseHandle.OwnerID)
	result, runErr := r.Runner.Run(ctx, run.SessionID, "", def, nil, run.UserMessage, nil, emitter, extras)

	if runErr != nil {
		code := "INTERNAL"
		if errors.Is(runErr, lease.ErrFenced) {
			code = "FENCED"
		}
		payload, _ := json.Marshal(map[string]string{"code": code, "message": runErr.Error()})
		_ = emitter.Emit(context.Background(), planner.Event{
			SessionID: run.SessionID, Type: planner.EventError, Data: payload, TimestampMs: time.Now().UnixMilli(),
		})
		metrics.RecoveryResumed.WithLabelValues("error").Inc()
		slog.Warn("recovery_resume_failed", "run_id", run.ID, "err", runErr)
		return runErr
	}

	payload, _ := json.Marshal(map[string]any{
		"final_answer": result.Answer,
		"iterations":   result.Iterations,
		"token_usage":  result.Usage,
		"run_id":       run.ID,
		"request_id":   run.RequestID,
		"recovered":    true,
	})
	if err := emitter.Emit(context.Background(), planner.Event{
		SessionID: run.SessionID, Type: planner.EventDone, Data: payload, TimestampMs: time.Now().UnixMilli(),
	}); err != nil {
		metrics.RecoveryResumed.WithLabelValues("error").Inc()
		return err
	}
	metrics.RecoveryResumed.WithLabelValues("ok").Inc()
	slog.Info("recovery_resume_ok", "run_id", run.ID, "iterations", result.Iterations)
	return nil
}

func (r *Resumer) failRun(ctx context.Context, owner runstore.Ownership, code, msg string) error {
	latest, err := r.Runs.GetByID(ctx, owner.RunID)
	if err != nil {
		return err
	}
	if runstatus.Terminal(latest.Status) {
		return nil
	}
	return r.Runs.UpdateStatusOwned(ctx, owner, latest.Status, runstatus.Failed, code, msg)
}

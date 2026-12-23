package recovery

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync/atomic"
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
	Runs            runstore.Store
	Leases          lease.Manager
	Runner          *agentrt.Runner
	ParseDefinition ParseDefinitionFunc
}

// Resume 假定调用方已持有 leaseHandle，并负责续租与最终 Release。
// 事件仅写库（无 stream）；客户端重连凭 resume_from_seq 取回。
func (r *Resumer) Resume(ctx context.Context, run *runstore.Run, leaseHandle lease.Handle) error {
	if r == nil || r.Runner == nil || r.Runs == nil || r.ParseDefinition == nil {
		return errors.New("recovery: resumer not configured")
	}
	if err := r.Leases.Assert(ctx, leaseHandle); err != nil {
		metrics.RecoveryResumed.WithLabelValues("skipped").Inc()
		return err
	}

	from := run.Status
	if from != runstatus.Recovering && from != runstatus.Running {
		if err := r.Runs.UpdateStatus(ctx, run.ID, from, runstatus.Recovering, "", "recovery resume takeover"); err != nil {
			slog.Warn("recovery_status_to_recovering", "run_id", run.ID, "err", err)
		} else {
			from = runstatus.Recovering
		}
	}
	if from == runstatus.Recovering {
		if err := r.Runs.UpdateStatus(ctx, run.ID, runstatus.Recovering, runstatus.Running, "", ""); err != nil {
			slog.Warn("recovery_status_to_running", "run_id", run.ID, "err", err)
		}
	}

	def, err := r.ParseDefinition(run.DefinitionSnapshot)
	if err != nil {
		metrics.RecoveryResumed.WithLabelValues("error").Inc()
		_ = r.failRun(ctx, run.ID, "DEFINITION_INVALID", err.Error())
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
	var seq atomic.Int64
	seq.Store(latest.LastEventSeq)

	checkpointSink := planner.CheckpointSinkFunc(func(c context.Context, kind string, payload []byte) error {
		if err := r.Leases.Assert(c, leaseHandle); err != nil {
			return err
		}
		_, err := r.Runs.SaveCheckpoint(c, run.ID, kind, payload)
		return err
	})

	// 批量落库缓冲：恢复路径无实时客户端，将连续 TOKEN 合并为单事务批量写入，降低 PG 写放大
	var pendingMu struct {
		events []runstore.Event
	}
	flushPending := func(c context.Context) error {
		if len(pendingMu.events) == 0 {
			return nil
		}
		if err := r.Leases.Assert(c, leaseHandle); err != nil {
			return err
		}
		if err := r.Runs.AppendEventsBatch(c, pendingMu.events); err != nil {
			if errors.Is(err, runstore.ErrFenced) {
				return lease.ErrFenced
			}
			metrics.EventPersistFailed.Inc()
			slog.Error("recovery_event_persist_failed", "run_id", run.ID, "batch_size", len(pendingMu.events), "err", err)
			return err
		}
		pendingMu.events = pendingMu.events[:0]
		return nil
	}

	emitter := planner.EmitterFunc(func(c context.Context, e planner.Event) error {
		n := seq.Add(1)
		rs := runstatus.Running
		switch e.Type {
		case planner.EventDone:
			rs = runstatus.Succeeded
		case planner.EventError:
			rs = runstatus.Failed
		case planner.EventConfirmRequest:
			rs = runstatus.WaitingConfirm
		}
		pendingMu.events = append(pendingMu.events, runstore.Event{
			RunID:        run.ID,
			EventSeq:     n,
			EventType:    string(e.Type),
			Data:         e.Data,
			AgentName:    e.AgentName,
			RunStatus:    rs,
			FencingToken: leaseHandle.Token,
		})
		if e.Type != planner.EventToken || len(pendingMu.events) >= 32 {
			return flushPending(c)
		}
		return nil
	})

	extras := &agentrt.RunExtras{
		Checkpoints:  checkpointSink,
		Resume:       resumeState,
		FencingToken: leaseHandle.Token,
		RunID:        run.ID,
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

func (r *Resumer) failRun(ctx context.Context, runID, code, msg string) error {
	latest, err := r.Runs.GetByID(ctx, runID)
	if err != nil {
		return err
	}
	if runstatus.Terminal(latest.Status) {
		return nil
	}
	return r.Runs.UpdateStatus(ctx, runID, latest.Status, runstatus.Failed, code, msg)
}

package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/agent-platform/agent-engine/api/agentpb"
	agentrt "github.com/agent-platform/agent-engine/internal/agent"
	"github.com/agent-platform/agent-engine/internal/controlbus"
	"github.com/agent-platform/agent-engine/internal/eventq"
	"github.com/agent-platform/agent-engine/internal/lease"
	"github.com/agent-platform/agent-engine/internal/llm"
	"github.com/agent-platform/agent-engine/internal/metrics"
	"github.com/agent-platform/agent-engine/internal/otelx"
	"github.com/agent-platform/agent-engine/internal/planner"
	"github.com/agent-platform/agent-engine/internal/ratelimit"
	"github.com/agent-platform/agent-engine/internal/runstatus"
	"github.com/agent-platform/agent-engine/internal/runstore"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

const (
	defaultLeaseTTL        = 30 * time.Second
	eventBatchMax          = 32
	eventBatchFlushTimeout = 50 * time.Millisecond
)

// errEventPersistFailed AppendEvent 失败：事件未推送，流已发终态 ERROR。
var errEventPersistFailed = errors.New("event persist failed")

// EngineServer 实现 agentpb.AgentEngineServer
type EngineServer struct {
	agentpb.UnimplementedAgentEngineServer

	runner      *agentrt.Runner
	sessions    *agentrt.SessionManager
	confirmHub  *planner.ConfirmHub
	runs        runstore.Store
	owned       runstore.OwnedStore
	leases      lease.Manager
	limiter     ratelimit.Limiter
	ownerID     string
	leaseTTL    time.Duration
	queueSize   int
	queuePolicy eventq.Policy
	controlBus  controlbus.Bus
}

// EngineDeps 构造 EngineServer 的依赖。
type EngineDeps struct {
	Runner      *agentrt.Runner
	Sessions    *agentrt.SessionManager
	ConfirmHub  *planner.ConfirmHub
	Runs        runstore.Store
	Leases      lease.Manager // 必填；nil 时 Chat fail-closed
	Limiter     ratelimit.Limiter
	OwnerID     string
	LeaseTTL    time.Duration
	QueueSize   int
	QueuePolicy eventq.Policy
	ControlBus  controlbus.Bus // 可选：多实例跨节点 Cancel/Confirm 广播
}

func NewEngineServer(runner *agentrt.Runner, sessions *agentrt.SessionManager, hub *planner.ConfirmHub, runs runstore.Store) *EngineServer {
	return NewEngineServerWith(EngineDeps{
		Runner: runner, Sessions: sessions, ConfirmHub: hub, Runs: runs,
	})
}

func NewEngineServerWith(d EngineDeps) *EngineServer {
	if d.Runs == nil {
		d.Runs = runstore.NewMemoryStore()
	}
	if d.OwnerID == "" {
		d.OwnerID = "engine-" + uuid.NewString()[:8]
	}
	if d.LeaseTTL <= 0 {
		d.LeaseTTL = defaultLeaseTTL
	}
	if d.Limiter == nil {
		d.Limiter = ratelimit.NopLimiter{}
	}
	if d.QueueSize < 1 {
		d.QueueSize = 64
	}
	if d.QueuePolicy == "" {
		d.QueuePolicy = eventq.PolicyDropTokens
	}
	owned, _ := d.Runs.(runstore.OwnedStore)
	return &EngineServer{
		runner:      d.Runner,
		sessions:    d.Sessions,
		confirmHub:  d.ConfirmHub,
		runs:        d.Runs,
		owned:       owned,
		leases:      d.Leases,
		limiter:     d.Limiter,
		ownerID:     d.OwnerID,
		leaseTTL:    d.LeaseTTL,
		queueSize:   d.QueueSize,
		queuePolicy: d.QueuePolicy,
		controlBus:  d.ControlBus,
	}
}

// Chat 对话入口：租约门控 + ReAct + 事件流式返回（支持 Last-Event-ID / resume_from_seq）。
func (s *EngineServer) Chat(req *agentpb.AgentRequest, stream agentpb.AgentEngine_ChatServer) error {
	sessionID := req.GetSessionId()
	requestID := req.GetRequestId()
	if requestID == "" {
		requestID = uuid.NewString()
	}
	candidateRunID := req.GetRunId()
	if candidateRunID == "" {
		candidateRunID = uuid.NewString()
	}
	resumeFrom := req.GetResumeFromSeq()

	def := convertDefinition(req.GetDefinition())
	if def == nil {
		return s.sendError(stream, sessionID, candidateRunID, 0, "INTERNAL", "缺少 Agent 定义")
	}

	// 四级限流：优先使用 gRPC metadata 中的真实用户 ID（x-user-id），缺失时回退 sessionID
	userKey := sessionID
	if md, ok := metadata.FromIncomingContext(stream.Context()); ok {
		if vals := md.Get("x-user-id"); len(vals) > 0 && strings.TrimSpace(vals[0]) != "" {
			userKey = strings.TrimSpace(vals[0])
		}
	}
	model := def.Model
	existing, lookupErr := s.runs.GetByRequestID(stream.Context(), requestID)
	if lookupErr != nil && !errors.Is(lookupErr, runstore.ErrNotFound) {
		return s.sendError(stream, sessionID, candidateRunID, 0, "STORE_UNAVAILABLE", "读取已有请求失败: "+lookupErr.Error())
	}
	if lookupErr == nil {
		if existing == nil {
			return s.sendError(stream, sessionID, candidateRunID, 0, "STORE_UNAVAILABLE", "运行存储返回空请求")
		}
		if existing.SessionID != sessionID || existing.AgentID != req.GetAgentId() {
			return s.sendError(stream, sessionID, existing.ID, 0, "REQUEST_CONFLICT", "request_id 已绑定其他会话或 Agent")
		}
		if !runstatus.Terminal(existing.Status) {
			frozen, err := DefinitionFromSnapshot(existing.DefinitionSnapshot)
			if err != nil {
				return s.sendError(stream, sessionID, existing.ID, 0, "DEFINITION_INVALID", "已保存的 Agent 定义无效: "+err.Error())
			}
			model = frozen.Model
		}
	}
	model = s.runner.ResolveModel(model)
	def.Model = s.runner.ResolveModel(def.Model)
	admittedModel := model
	rlKey := ratelimit.Key{
		User:  userKey,
		Agent: req.GetAgentId(),
		Model: model,
	}
	if err := s.limiter.Allow(stream.Context(), rlKey); err != nil {
		dim := "unknown"
		if errors.Is(err, ratelimit.ErrLimited) {
			if i := strings.LastIndex(err.Error(), ": "); i >= 0 {
				dim = strings.TrimSpace(err.Error()[i+2:])
			}
			metrics.RateLimitRejected.WithLabelValues(dim).Inc()
			return s.sendError(stream, sessionID, candidateRunID, 0, "RATE_LIMITED", err.Error())
		}
		if errors.Is(err, ratelimit.ErrUnavailable) {
			metrics.RateLimitRejected.WithLabelValues("unavailable").Inc()
			return s.sendError(stream, sessionID, candidateRunID, 0, "RATE_LIMIT_UNAVAILABLE", "限流后端不可用（fail-closed）: "+err.Error())
		}
		return s.sendError(stream, sessionID, candidateRunID, 0, "RATE_LIMITED", err.Error())
	}

	metrics.SessionsActive.Inc()
	defer metrics.SessionsActive.Dec()
	chatStart := time.Now()
	var firstEventOnce sync.Once

	if s.leases == nil {
		return s.sendError(stream, sessionID, candidateRunID, 0, "LEASE_UNAVAILABLE", "租约管理器未配置，拒绝无锁执行")
	}
	if s.owned == nil {
		return s.sendError(stream, sessionID, candidateRunID, 0, "STORE_UNAVAILABLE", "运行存储不支持持久执行权，拒绝执行")
	}
	if err := s.leases.Ping(stream.Context()); err != nil {
		return s.sendError(stream, sessionID, candidateRunID, 0, "LEASE_UNAVAILABLE", "Redis 租约不可用（fail-closed）: "+err.Error())
	}

	snapshotDefinition := req.GetDefinition()
	if snapshotDefinition.Model != def.Model {
		// Freeze the resolved default for new runs while preserving the caller's
		// protobuf. Existing blank snapshots keep their historical defaulting.
		snapshotDefinition = proto.Clone(snapshotDefinition).(*agentpb.AgentDefinition)
		snapshotDefinition.Model = def.Model
	}
	for i, worker := range snapshotDefinition.GetWorkers() {
		if worker.GetDefinition() == nil || worker.GetDefinition().Model != "" {
			continue
		}
		if snapshotDefinition == req.GetDefinition() {
			snapshotDefinition = proto.Clone(snapshotDefinition).(*agentpb.AgentDefinition)
		}
		snapshotDefinition.Workers[i].Definition.Model = s.runner.ResolveModel("")
	}
	snap, _ := protojson.Marshal(snapshotDefinition)
	hash := runstore.HashDefinition(snap)
	initialMessages := make([]llm.Message, 0, len(req.GetHistory())+2)
	if def.SystemPrompt != "" {
		initialMessages = append(initialMessages, llm.Message{Role: "system", Content: def.SystemPrompt})
	}
	initialMessages = append(initialMessages, convertHistory(req.GetHistory())...)
	if req.GetUserMessage() != "" {
		initialMessages = append(initialMessages, llm.Message{Role: "user", Content: req.GetUserMessage()})
	}
	initialPayload, err := json.Marshal(planner.CheckpointPayload{Messages: initialMessages, Iteration: 1})
	if err != nil {
		return s.sendError(stream, sessionID, candidateRunID, 0, "REQUEST_INVALID", "初始历史无效: "+err.Error())
	}
	run, created, err := s.runs.CreateOrGet(stream.Context(), runstore.CreateParams{
		ID:                 candidateRunID,
		RequestID:          requestID,
		SessionID:          sessionID,
		AgentID:            req.GetAgentId(),
		AgentVersion:       req.GetAgentVersion(),
		DefinitionSnapshot: snap,
		DefinitionHash:     hash,
		UserMessage:        req.GetUserMessage(),
		TraceID:            req.GetTraceId(),
		InitialCheckpoint:  &runstore.Checkpoint{Kind: runstore.CheckpointPreLLM, Payload: initialPayload},
	})
	if err != nil {
		return s.sendError(stream, sessionID, candidateRunID, 0, "INTERNAL", "创建 run 失败: "+err.Error())
	}
	runID := run.ID
	if run.SessionID != sessionID || run.AgentID != req.GetAgentId() {
		return s.sendError(stream, sessionID, runID, 0, "REQUEST_CONFLICT", "request_id 已绑定其他会话或 Agent")
	}
	slog.Info("chat_start",
		"session", sessionID,
		"agent", req.GetAgentId(),
		"request_id", requestID,
		"run_id", runID,
		"created", created,
		"resume_from_seq", resumeFrom,
		"status", run.Status,
		"owner", s.ownerID,
	)

	// 相同 request_id 且已终态：从持久化事件续传/重放，不二次执行。
	if !created && runstatus.Terminal(run.Status) {
		return s.replayEvents(stream, runID, resumeFrom)
	}
	userMessage := run.UserMessage
	if !created {
		def, err = DefinitionFromSnapshot(run.DefinitionSnapshot)
		if err != nil {
			return s.sendError(stream, sessionID, runID, 0, "DEFINITION_INVALID", "已保存的 Agent 定义无效: "+err.Error())
		}
		model = s.runner.ResolveModel(def.Model)
		if model != admittedModel {
			return s.sendError(stream, sessionID, runID, 0, "REQUEST_CONFLICT", "并发请求已冻结其他模型，请使用相同 request_id 重试")
		}
	}

	// 进行中重连：先回放已持久化事件（at-least-once，允许重复）。
	if !created && resumeFrom > 0 {
		if err := s.replayEvents(stream, runID, resumeFrom); err != nil {
			return err
		}
		// 刷新 run 状态（回放不改变状态，但 LastEventSeq 可能已更新）
		if latest, err := s.runs.GetByID(stream.Context(), runID); err == nil {
			run = latest
			if runstatus.Terminal(run.Status) {
				return nil
			}
		}
	}

	leaseHandle, err := s.leases.Acquire(stream.Context(), runID, s.ownerID, s.leaseTTL)
	if err != nil {
		code := "RUN_IN_PROGRESS"
		msg := "相同 request_id 的 run 仍由其他 owner 执行"
		if errors.Is(err, lease.ErrUnavailable) {
			code = "LEASE_UNAVAILABLE"
			msg = "Redis 租约不可用（fail-closed）: " + err.Error()
		} else if errors.Is(err, lease.ErrNotAcquired) {
			// 已回放事件后仍无法接管：告知客户端可稍后用 Last-Event-ID 再连
			if resumeFrom > 0 {
				return s.sendError(stream, sessionID, runID, run.LastEventSeq, code, msg)
			}
			return s.sendError(stream, sessionID, runID, 0, code, msg)
		}
		return s.sendError(stream, sessionID, runID, 0, code, msg)
	}
	defer func() {
		_ = s.leases.Release(context.Background(), leaseHandle)
	}()

	ctx, done := s.sessions.Track(stream.Context(), sessionID)
	defer done()
	runExecCtx, runExecCancel := context.WithCancel(ctx)
	defer runExecCancel()

	// 续租 goroutine：续租失败立即 cancel 执行上下文，禁止失租后继续调用 LLM / 工具
	renewCtx, renewCancel := context.WithCancel(context.Background())
	defer renewCancel()
	go s.renewLoop(renewCtx, leaseHandle, runExecCancel)
	owner := runstore.Ownership{RunID: runID, Token: leaseHandle.Token}
	run, err = s.owned.ClaimOwnership(runExecCtx, owner)
	if errors.Is(err, runstore.ErrTerminal) {
		return s.replayEvents(stream, runID, resumeFrom)
	}
	if err != nil {
		return s.sendError(stream, sessionID, runID, 0, "FENCED", "持久执行权获取失败: "+err.Error())
	}

	var resumeState *planner.ResumeState
	if !created && !runstatus.Terminal(run.Status) {
		from := run.Status
		if from != runstatus.Recovering && from != runstatus.Pending {
			if err := s.owned.UpdateStatusOwned(runExecCtx, owner, from, runstatus.Recovering, "", ""); err != nil {
				return s.sendError(stream, sessionID, runID, run.LastEventSeq, "FENCED", "运行状态更新失败: "+err.Error())
			} else {
				from = runstatus.Recovering
			}
		}
		resumeState, err = planner.LoadResumeState(runExecCtx, s.runs, runID)
		if err != nil {
			code := "CHECKPOINT_READ_FAILED"
			if errors.Is(err, planner.ErrInvalidCheckpoint) {
				code = "CHECKPOINT_INVALID"
				_ = s.owned.UpdateStatusOwned(runExecCtx, owner, from, runstatus.Failed, code, err.Error())
			}
			return s.sendError(stream, sessionID, runID, run.LastEventSeq, code, err.Error())
		}
		if from == runstatus.Recovering {
			if err := s.owned.UpdateStatusOwned(runExecCtx, owner, runstatus.Recovering, runstatus.Running, "", ""); err != nil {
				return s.sendError(stream, sessionID, runID, run.LastEventSeq, "FENCED", "运行状态更新失败: "+err.Error())
			}
		} else if from == runstatus.Pending {
			if err := s.owned.UpdateStatusOwned(runExecCtx, owner, runstatus.Pending, runstatus.Running, "", ""); err != nil {
				return s.sendError(stream, sessionID, runID, run.LastEventSeq, "FENCED", "运行状态更新失败: "+err.Error())
			}
		}
	} else if run.Status == runstatus.Pending {
		if err := s.owned.UpdateStatusOwned(runExecCtx, owner, runstatus.Pending, runstatus.Running, "", ""); err != nil {
			return s.sendError(stream, sessionID, runID, run.LastEventSeq, "FENCED", "运行状态更新失败: "+err.Error())
		}
	}

	history := convertHistory(req.GetHistory())
	var seq atomic.Int64
	seq.Store(run.LastEventSeq) // 从已有序号续编，避免恢复撞号

	checkpointSink := planner.CheckpointSinkFunc(func(c context.Context, kind string, payload []byte) error {
		if err := s.leases.Assert(c, leaseHandle); err != nil {
			return err
		}
		_, err := s.owned.SaveCheckpointOwned(c, owner, kind, payload)
		if errors.Is(err, runstore.ErrFenced) {
			return lease.ErrFenced
		}
		return err
	})
	assertOwnership := func(c context.Context) error {
		if err := s.leases.Assert(c, leaseHandle); err != nil {
			return err
		}
		if err := runstore.AssertOwnership(c, s.runs, owner); err != nil {
			if errors.Is(err, runstore.ErrFenced) {
				return lease.ErrFenced
			}
			return err
		}
		return nil
	}

	events := eventq.New(s.queueSize, s.queuePolicy)
	senderStopped := make(chan struct{})
	sendDone := make(chan error, 1)
	go func() {
		defer close(senderStopped)
		type pendingItem struct {
			ev     planner.Event
			storeE runstore.Event
			status agentpb.RunStatus
		}
		batch := make([]pendingItem, 0, eventBatchMax)
		timer := time.NewTimer(eventBatchFlushTimeout)
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		defer timer.Stop()
		timerActive := false
		resetTimer := func() {
			if !timerActive {
				timer.Reset(eventBatchFlushTimeout)
				timerActive = true
			}
		}
		stopTimer := func() {
			if timerActive {
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				timerActive = false
			}
		}

		// flushBatch：1 次 Redis Assert + 1 次 PG 单事务批量写入；成功后按原顺序逐条推送（维持 persist-before-send 不变量）。
		flushBatch := func() error {
			if len(batch) == 0 {
				return nil
			}
			stopTimer()
			opCtx, opCancel := context.WithTimeout(context.Background(), 5*time.Second)
			if assertErr := s.leases.Assert(opCtx, leaseHandle); assertErr != nil {
				opCancel()
				slog.Warn("event_write_fenced", "run_id", runID, "err", assertErr)
				runExecCancel()
				return assertErr
			}
			storeEvents := make([]runstore.Event, len(batch))
			for i, item := range batch {
				storeEvents[i] = item.storeE
			}
			appendErr := s.runs.AppendEventsBatch(opCtx, storeEvents)
			opCancel()
			if appendErr != nil {
				if errors.Is(appendErr, runstore.ErrFenced) {
					slog.Warn("event_append_fenced", "run_id", runID, "token", leaseHandle.Token)
					runExecCancel()
					return lease.ErrFenced
				}
				lastItem := batch[len(batch)-1]
				metrics.EventPersistFailed.Inc()
				slog.Error("event_persist_failed", "run_id", runID, "batch_size", len(batch), "type", lastItem.ev.Type, "err", appendErr)
				pCtx, pCancel := context.WithTimeout(context.Background(), 5*time.Second)
				if latest, gerr := s.runs.GetByID(pCtx, runID); gerr == nil && !runstatus.Terminal(latest.Status) {
					_ = s.owned.UpdateStatusOwned(pCtx, owner, latest.Status, runstatus.Failed, "EVENT_PERSIST_FAILED", appendErr.Error())
				}
				pCancel()
				payload, _ := json.Marshal(map[string]string{
					"code":    "EVENT_PERSIST_FAILED",
					"message": "事件落库失败，未推送该事件: " + appendErr.Error(),
				})
				_ = stream.Send(&agentpb.AgentEvent{
					SessionId:   lastItem.ev.SessionID,
					Type:        agentpb.AgentEvent_ERROR,
					Data:        string(payload),
					TimestampMs: time.Now().UnixMilli(),
					AgentName:   lastItem.ev.AgentName,
					EventSeq:    lastItem.storeE.EventSeq,
					RunId:       runID,
					RunStatus:   agentpb.RunStatus_FAILED,
				})
				runExecCancel()
				return errEventPersistFailed
			}
			for _, item := range batch {
				if !shouldEmitSeq(item.storeE.EventSeq, resumeFrom) {
					continue
				}
				if err := stream.Send(toProtoEvent(item.ev, runID, item.storeE.EventSeq, item.status)); err != nil {
					runExecCancel()
					return err
				}
				firstEventOnce.Do(func() {
					metrics.FirstEventLatency.Observe(time.Since(chatStart).Seconds())
				})
			}
			batch = batch[:0]
			return nil
		}

		ch := events.C()
		for {
			select {
			case e, ok := <-ch:
				if !ok {
					if err := flushBatch(); err != nil {
						sendDone <- err
						return
					}
					if n := events.Dropped(); n > 0 {
						metrics.EventQueueDropped.Add(float64(n))
					}
					if n := events.Rejected(); n > 0 {
						metrics.EventQueueRejected.Add(float64(n))
					}
					sendDone <- nil
					return
				}
				n := seq.Add(1)
				status := agentpb.RunStatus_RUNNING
				rs := runstatus.Running
				switch e.Type {
				case planner.EventDone:
					status = agentpb.RunStatus_SUCCEEDED
					rs = runstatus.Succeeded
				case planner.EventError:
					status = agentpb.RunStatus_FAILED
					rs = runstatus.Failed
				case planner.EventConfirmRequest:
					status = agentpb.RunStatus_WAITING_CONFIRM
					rs = runstatus.WaitingConfirm
				}
				batch = append(batch, pendingItem{
					ev: e,
					storeE: runstore.Event{
						RunID:        runID,
						EventSeq:     n,
						EventType:    string(e.Type),
						Data:         e.Data,
						AgentName:    e.AgentName,
						RunStatus:    rs,
						FencingToken: leaseHandle.Token,
					},
					status: status,
				})
				// 非 TOKEN 边界事件或满批立即落库并推送；纯 TOKEN 流合并批量落库（≤50ms）
				if e.Type != planner.EventToken || len(batch) >= eventBatchMax {
					if err := flushBatch(); err != nil {
						sendDone <- err
						return
					}
				} else {
					resetTimer()
				}
			case <-timer.C:
				timerActive = false
				if err := flushBatch(); err != nil {
					sendDone <- err
					return
				}
			}
		}
	}()

	emitter := events.Emitter()

	extras := &agentrt.RunExtras{
		Checkpoints:     checkpointSink,
		Resume:          resumeState,
		FencingToken:    leaseHandle.Token,
		RunID:           runID,
		AssertOwnership: assertOwnership,
	}

	runCtx, span := otelx.Start(runExecCtx, otelx.SpanAgentRun,
		attribute.String("run.id", runID),
		attribute.String("session.id", sessionID),
		attribute.String("agent.id", req.GetAgentId()),
		attribute.String("llm.model", model),
	)
	runStart := time.Now()
	result, runErr := s.runner.Run(runCtx, sessionID, "", def, history, userMessage, nil, emitter, extras)
	runDur := time.Since(runStart).Seconds()
	otelx.End(span, runErr)
	if runErr != nil {
		metrics.AgentRuns.WithLabelValues("error").Inc()
		metrics.AgentRunDuration.WithLabelValues("error").Observe(runDur)
	} else {
		metrics.AgentRuns.WithLabelValues("ok").Inc()
		metrics.AgentRunDuration.WithLabelValues("ok").Observe(runDur)
		metrics.ReactIterations.Observe(float64(result.Iterations))
		if result.Usage.PromptTokens > 0 {
			metrics.TokensTotal.WithLabelValues("prompt").Add(float64(result.Usage.PromptTokens))
		}
		if result.Usage.CompletionTokens > 0 {
			metrics.TokensTotal.WithLabelValues("completion").Add(float64(result.Usage.CompletionTokens))
		}
	}

	termCtx, termCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer termCancel()
	if runErr != nil {
		code := "INTERNAL"
		switch {
		case errors.Is(runErr, lease.ErrFenced):
			code = "FENCED"
		case errors.Is(runErr, eventq.ErrSlowConsumer):
			code = "SLOW_CONSUMER"
		case ctx.Err() == context.Canceled:
			code = "CANCELLED"
		case ctx.Err() == context.DeadlineExceeded:
			code = "TIMEOUT"
		}
		payload, _ := json.Marshal(map[string]string{"code": code, "message": runErr.Error()})
		if err := sendTerminalEvent(termCtx, events, senderStopped, planner.Event{SessionID: sessionID, Type: planner.EventError, Data: payload, TimestampMs: time.Now().UnixMilli()}); err != nil {
			slog.Warn("terminal_error_enqueue_failed", "run_id", runID, "err", err)
		}
	} else {
		payload, _ := json.Marshal(map[string]any{
			"final_answer": result.Answer,
			"iterations":   result.Iterations,
			"token_usage":  result.Usage,
			"run_id":       runID,
			"request_id":   requestID,
		})
		if err := sendTerminalEvent(termCtx, events, senderStopped, planner.Event{SessionID: sessionID, Type: planner.EventDone, Data: payload, TimestampMs: time.Now().UnixMilli()}); err != nil {
			slog.Warn("terminal_done_enqueue_failed", "run_id", runID, "err", err)
		}
	}

	events.Close()
	if err := <-sendDone; err != nil {
		if errors.Is(err, lease.ErrFenced) {
			return s.sendError(stream, sessionID, runID, seq.Load(), "FENCED", "旧 owner 已被 fencing，停止写入")
		}
		if errors.Is(err, errEventPersistFailed) {
			// 终态 ERROR 已在发送协程推送，勿重复 Send
			return nil
		}
		return err
	}
	slog.Info("chat_end", "session", sessionID, "run_id", runID, "request_id", requestID,
		"queue_dropped", events.Dropped(), "queue_rejected", events.Rejected(), "err", runErr)
	return nil
}

func sendTerminalEvent(ctx context.Context, q *eventq.Queue, senderStopped <-chan struct{}, e planner.Event) error {
	// 若发送协程已经退出（例如落库失败/fenced/流断开），避免向已无人消费的队列阻塞
	select {
	case <-senderStopped:
		return errors.New("event sender already stopped")
	default:
	}
	stopCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		select {
		case <-senderStopped:
			cancel()
		case <-stopCtx.Done():
		}
	}()
	return q.SendBlocking(stopCtx, e)
}

func (s *EngineServer) renewLoop(ctx context.Context, h lease.Handle, onLost context.CancelFunc) {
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
			if err := s.leases.Renew(ctx, h); err != nil {
				slog.Warn("lease_renew_failed_cancelling_run", "run_id", h.RunID, "err", err)
				if onLost != nil {
					onLost()
				}
				return
			}
		}
	}
}

func (s *EngineServer) replayEvents(stream agentpb.AgentEngine_ChatServer, runID string, resumeFrom int64) error {
	evs, err := s.runs.ListEventsAfter(stream.Context(), runID, resumeFrom)
	if err != nil {
		return err
	}
	for _, e := range evs {
		pe := &agentpb.AgentEvent{
			SessionId:   "",
			Type:        mapEventType(e.EventType),
			Data:        string(e.Data),
			TimestampMs: e.CreatedAt.UnixMilli(),
			AgentName:   e.AgentName,
			EventSeq:    e.EventSeq,
			RunId:       runID,
			RunStatus:   mapRunStatus(e.RunStatus),
		}
		if err := stream.Send(pe); err != nil {
			return err
		}
	}
	return nil
}

func mapEventType(t string) agentpb.AgentEvent_EventType {
	return protoEventType(planner.EventType(t))
}

func protoEventType(t planner.EventType) agentpb.AgentEvent_EventType {
	switch t {
	case planner.EventThought:
		return agentpb.AgentEvent_THOUGHT
	case planner.EventToolCall:
		return agentpb.AgentEvent_TOOL_CALL
	case planner.EventToolResult:
		return agentpb.AgentEvent_TOOL_RESULT
	case planner.EventConfirmRequest:
		return agentpb.AgentEvent_CONFIRM_REQUEST
	case planner.EventToken:
		return agentpb.AgentEvent_TOKEN
	case planner.EventDone:
		return agentpb.AgentEvent_DONE
	case planner.EventError:
		return agentpb.AgentEvent_ERROR
	default:
		return agentpb.AgentEvent_EVENT_TYPE_UNSPECIFIED
	}
}

func mapRunStatus(s runstatus.Status) agentpb.RunStatus {
	switch s {
	case runstatus.Pending:
		return agentpb.RunStatus_PENDING
	case runstatus.Running:
		return agentpb.RunStatus_RUNNING
	case runstatus.WaitingConfirm:
		return agentpb.RunStatus_WAITING_CONFIRM
	case runstatus.Succeeded:
		return agentpb.RunStatus_SUCCEEDED
	case runstatus.Failed:
		return agentpb.RunStatus_FAILED
	case runstatus.Cancelled:
		return agentpb.RunStatus_CANCELLED
	case runstatus.Recovering:
		return agentpb.RunStatus_RECOVERING
	default:
		return agentpb.RunStatus_RUN_STATUS_UNSPECIFIED
	}
}

// CancelSession 用户主动终止（本地取消 + Redis Pub/Sub 跨实例广播）
func (s *EngineServer) CancelSession(ctx context.Context, ref *agentpb.SessionRef) (*agentpb.Empty, error) {
	sid := ref.GetSessionId()
	ok := s.sessions.Cancel(sid)
	if !ok && s.controlBus != nil {
		if err := s.controlBus.PublishCancel(ctx, sid); err != nil {
			slog.Warn("cancel_session_broadcast_failed", "session", sid, "err", err)
		}
	}
	slog.Info("cancel_session", "session", sid, "local_found", ok, "broadcast", !ok && s.controlBus != nil)
	return &agentpb.Empty{}, nil
}

// ConfirmToolCall 危险工具确认应答（本地唤醒 + Redis Pub/Sub 跨实例广播）
func (s *EngineServer) ConfirmToolCall(ctx context.Context, c *agentpb.ToolConfirmation) (*agentpb.Empty, error) {
	s.confirmHub.Resolve(c.GetSessionId(), c.GetCallId(), planner.ConfirmDecision{
		Approved: c.GetApproved(),
		Reason:   c.GetReason(),
	})
	if s.controlBus != nil {
		if err := s.controlBus.PublishConfirm(ctx, controlbus.ConfirmMsg{
			SessionID: c.GetSessionId(),
			CallID:    c.GetCallId(),
			Approved:  c.GetApproved(),
			Reason:    c.GetReason(),
		}); err != nil {
			slog.Warn("confirm_broadcast_failed", "session", c.GetSessionId(), "call_id", c.GetCallId(), "err", err)
		}
	}
	return &agentpb.Empty{}, nil
}

func (s *EngineServer) sendError(stream agentpb.AgentEngine_ChatServer, sessionID, runID string, seq int64, code, msg string) error {
	payload, _ := json.Marshal(map[string]string{"code": code, "message": msg})
	return stream.Send(&agentpb.AgentEvent{
		SessionId:   sessionID,
		Type:        agentpb.AgentEvent_ERROR,
		Data:        string(payload),
		TimestampMs: time.Now().UnixMilli(),
		EventSeq:    seq,
		RunId:       runID,
		RunStatus:   agentpb.RunStatus_FAILED,
	})
}

// DefinitionFromSnapshot 从 run.definition_snapshot（protojson）解析引擎侧定义。
// 供恢复续跑与 Chat 路径共用。
func DefinitionFromSnapshot(snap []byte) (*agentrt.Definition, error) {
	if len(snap) == 0 {
		return nil, errors.New("empty definition snapshot")
	}
	var pb agentpb.AgentDefinition
	if err := protojson.Unmarshal(snap, &pb); err != nil {
		return nil, err
	}
	def := convertDefinition(&pb)
	if def == nil {
		return nil, errors.New("invalid definition snapshot")
	}
	return def, nil
}

// ---- proto <-> 内部结构转换 ----

func convertDefinition(d *agentpb.AgentDefinition) *agentrt.Definition {
	if d == nil {
		return nil
	}
	workers := d.GetWorkers()
	def := &agentrt.Definition{
		SystemPrompt:  d.GetSystemPrompt(),
		Model:         d.GetModel(),
		Temperature:   d.GetTemperature(),
		ToolIDs:       d.GetToolIds(),
		KbIDs:         d.GetKbIds(),
		Mode:          d.GetMode(),
		MaxIterations: int(d.GetMaxIterations()),
		McpServers:    d.GetMcpServers(),
		Workers:       make([]agentrt.WorkerDef, 0, len(workers)),
	}
	for _, w := range workers {
		def.Workers = append(def.Workers, agentrt.WorkerDef{
			Name:        w.GetName(),
			Description: w.GetDescription(),
			Definition:  convertDefinition(w.GetDefinition()),
		})
	}
	return def
}

func convertHistory(hs []*agentpb.HistoryMessage) []llm.Message {
	out := make([]llm.Message, 0, len(hs))
	for _, h := range hs {
		m := llm.Message{Role: h.GetRole(), Content: h.GetContent(), ToolCallID: h.GetToolCallId()}
		if tcJSON := h.GetToolCallsJson(); tcJSON != "" {
			_ = json.Unmarshal([]byte(tcJSON), &m.ToolCalls)
		}
		out = append(out, m)
	}
	return out
}

func toProtoEvent(e planner.Event, runID string, seq int64, status agentpb.RunStatus) *agentpb.AgentEvent {
	return &agentpb.AgentEvent{
		SessionId:   e.SessionID,
		Type:        protoEventType(e.Type),
		Data:        string(e.Data),
		TimestampMs: e.TimestampMs,
		AgentName:   e.AgentName,
		EventSeq:    seq,
		RunId:       runID,
		RunStatus:   status,
	}
}

package server

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/agent-platform/agent-engine/api/agentpb"
	agentrt "github.com/agent-platform/agent-engine/internal/agent"
	"github.com/agent-platform/agent-engine/internal/llm"
	"github.com/agent-platform/agent-engine/internal/planner"
	"github.com/agent-platform/agent-engine/internal/runstatus"
	"github.com/agent-platform/agent-engine/internal/runstore"
	"github.com/google/uuid"
	"google.golang.org/protobuf/encoding/protojson"
)

// EngineServer 实现 agentpb.AgentEngineServer
type EngineServer struct {
	agentpb.UnimplementedAgentEngineServer

	runner     *agentrt.Runner
	sessions   *agentrt.SessionManager
	confirmHub *planner.ConfirmHub
	runs       runstore.Store
}

func NewEngineServer(runner *agentrt.Runner, sessions *agentrt.SessionManager, hub *planner.ConfirmHub, runs runstore.Store) *EngineServer {
	if runs == nil {
		runs = runstore.NewMemoryStore()
	}
	return &EngineServer{runner: runner, sessions: sessions, confirmHub: hub, runs: runs}
}

// Chat 对话入口：跑 ReAct 循环，事件流式返回。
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

	snap, _ := protojson.Marshal(req.GetDefinition())
	hash := runstore.HashDefinition(snap)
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
	})
	if err != nil {
		return s.sendError(stream, sessionID, candidateRunID, 0, "INTERNAL", "创建 run 失败: "+err.Error())
	}
	runID := run.ID
	slog.Info("chat_start",
		"session", sessionID,
		"agent", req.GetAgentId(),
		"request_id", requestID,
		"run_id", runID,
		"created", created,
		"resume_from_seq", resumeFrom,
		"status", run.Status,
	)

	// 相同 request_id 且已终态：从持久化事件续传/重放，不二次执行。
	if !created && runstatus.Terminal(run.Status) {
		return s.replayEvents(stream, runID, resumeFrom)
	}
	// 相同 request_id 仍在执行中：拒绝并发二次执行。
	if !created && !runstatus.Terminal(run.Status) && run.Status != runstatus.Pending {
		return s.sendError(stream, sessionID, runID, 0, "RUN_IN_PROGRESS", "相同 request_id 的 run 仍在执行")
	}

	ctx, done := s.sessions.Track(stream.Context(), sessionID)
	defer done()

	if run.Status == runstatus.Pending {
		if err := s.runs.UpdateStatus(ctx, runID, runstatus.Pending, runstatus.Running, "", ""); err != nil {
			slog.Warn("run_status_pending_to_running", "err", err)
		}
	}

	history := convertHistory(req.GetHistory())
	var seq atomic.Int64

	events := make(chan planner.Event, 64)
	sendDone := make(chan error, 1)
	go func() {
		for e := range events {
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
			_ = s.runs.AppendEvent(context.Background(), runstore.Event{
				RunID:     runID,
				EventSeq:  n,
				EventType: string(e.Type),
				Data:      e.Data,
				AgentName: e.AgentName,
				RunStatus: rs,
			})
			if !shouldEmitSeq(n, resumeFrom) {
				continue
			}
			if err := stream.Send(toProtoEvent(e, runID, n, status)); err != nil {
				sendDone <- err
				return
			}
		}
		sendDone <- nil
	}()

	emitter := planner.EmitterFunc(func(ctx context.Context, e planner.Event) error {
		select {
		case events <- e:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})

	result, runErr := s.runner.Run(ctx, sessionID, "", def, history, req.GetUserMessage(), nil, emitter)

	if runErr != nil {
		code := "INTERNAL"
		switch {
		case ctx.Err() == context.Canceled:
			code = "CANCELLED"
		case ctx.Err() == context.DeadlineExceeded:
			code = "TIMEOUT"
		}
		payload, _ := json.Marshal(map[string]string{"code": code, "message": runErr.Error()})
		events <- planner.Event{SessionID: sessionID, Type: planner.EventError, Data: payload, TimestampMs: time.Now().UnixMilli()}
	} else {
		payload, _ := json.Marshal(map[string]any{
			"final_answer": result.Answer,
			"iterations":   result.Iterations,
			"token_usage":  result.Usage,
			"run_id":       runID,
			"request_id":   requestID,
		})
		events <- planner.Event{SessionID: sessionID, Type: planner.EventDone, Data: payload, TimestampMs: time.Now().UnixMilli()}
	}

	close(events)
	if err := <-sendDone; err != nil {
		return err
	}
	slog.Info("chat_end", "session", sessionID, "run_id", runID, "request_id", requestID, "err", runErr)
	return nil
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
	switch planner.EventType(t) {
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

// CancelSession 用户主动终止
func (s *EngineServer) CancelSession(_ context.Context, ref *agentpb.SessionRef) (*agentpb.Empty, error) {
	ok := s.sessions.Cancel(ref.GetSessionId())
	slog.Info("cancel_session", "session", ref.GetSessionId(), "found", ok)
	return &agentpb.Empty{}, nil
}

// ConfirmToolCall 危险工具确认应答
func (s *EngineServer) ConfirmToolCall(_ context.Context, c *agentpb.ToolConfirmation) (*agentpb.Empty, error) {
	s.confirmHub.Resolve(c.GetSessionId(), c.GetCallId(), planner.ConfirmDecision{
		Approved: c.GetApproved(),
		Reason:   c.GetReason(),
	})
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

// ---- proto <-> 内部结构转换 ----

func convertDefinition(d *agentpb.AgentDefinition) *agentrt.Definition {
	if d == nil {
		return nil
	}
	def := &agentrt.Definition{
		SystemPrompt:  d.GetSystemPrompt(),
		Model:         d.GetModel(),
		Temperature:   d.GetTemperature(),
		ToolIDs:       d.GetToolIds(),
		KbIDs:         d.GetKbIds(),
		Mode:          d.GetMode(),
		MaxIterations: int(d.GetMaxIterations()),
		McpServers:    d.GetMcpServers(),
	}
	for _, w := range d.GetWorkers() {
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
	var t agentpb.AgentEvent_EventType
	switch e.Type {
	case planner.EventThought:
		t = agentpb.AgentEvent_THOUGHT
	case planner.EventToolCall:
		t = agentpb.AgentEvent_TOOL_CALL
	case planner.EventToolResult:
		t = agentpb.AgentEvent_TOOL_RESULT
	case planner.EventConfirmRequest:
		t = agentpb.AgentEvent_CONFIRM_REQUEST
	case planner.EventToken:
		t = agentpb.AgentEvent_TOKEN
	case planner.EventDone:
		t = agentpb.AgentEvent_DONE
	case planner.EventError:
		t = agentpb.AgentEvent_ERROR
	}
	return &agentpb.AgentEvent{
		SessionId:   e.SessionID,
		Type:        t,
		Data:        string(e.Data),
		TimestampMs: e.TimestampMs,
		AgentName:   e.AgentName,
		EventSeq:    seq,
		RunId:       runID,
		RunStatus:   status,
	}
}

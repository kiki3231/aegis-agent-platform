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
	"github.com/google/uuid"
)

// EngineServer 实现 agentpb.AgentEngineServer
type EngineServer struct {
	agentpb.UnimplementedAgentEngineServer

	runner     *agentrt.Runner
	sessions   *agentrt.SessionManager
	confirmHub *planner.ConfirmHub
}

func NewEngineServer(runner *agentrt.Runner, sessions *agentrt.SessionManager, hub *planner.ConfirmHub) *EngineServer {
	return &EngineServer{runner: runner, sessions: sessions, confirmHub: hub}
}

// Chat 对话入口：跑 ReAct 循环，事件流式返回。
func (s *EngineServer) Chat(req *agentpb.AgentRequest, stream agentpb.AgentEngine_ChatServer) error {
	sessionID := req.GetSessionId()
	runID := req.GetRunId()
	if runID == "" {
		runID = uuid.NewString()
	}
	requestID := req.GetRequestId()
	resumeFrom := req.GetResumeFromSeq()
	slog.Info("chat_start",
		"session", sessionID,
		"agent", req.GetAgentId(),
		"request_id", requestID,
		"run_id", runID,
		"resume_from_seq", resumeFrom,
	)

	// 会话级取消（CancelSession 触发）
	ctx, done := s.sessions.Track(stream.Context(), sessionID)
	defer done()

	def := convertDefinition(req.GetDefinition())
	if def == nil {
		return s.sendError(stream, sessionID, runID, 0, "INTERNAL", "缺少 Agent 定义")
	}
	history := convertHistory(req.GetHistory())

	var seq atomic.Int64

	// emitter：引擎内部事件 -> gRPC 流。stream.Send 非并发安全，串行化经由 channel。
	events := make(chan planner.Event, 64)
	sendDone := make(chan error, 1)
	go func() {
		for e := range events {
			n := seq.Add(1)
			if !shouldEmitSeq(n, resumeFrom) {
				continue // 续传：跳过已确认序号（完整重放在阶段 2 从持久化事件读取）
			}
			status := agentpb.RunStatus_RUNNING
			switch e.Type {
			case planner.EventDone:
				status = agentpb.RunStatus_SUCCEEDED
			case planner.EventError:
				status = agentpb.RunStatus_FAILED
			case planner.EventConfirmRequest:
				status = agentpb.RunStatus_WAITING_CONFIRM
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

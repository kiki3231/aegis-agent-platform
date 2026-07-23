package agent

import (
	"context"
	"sync"
	"time"

	"github.com/agent-platform/agent-engine/internal/llm"
	"github.com/agent-platform/agent-engine/internal/planner"
	"github.com/agent-platform/agent-engine/internal/rag"
	"github.com/agent-platform/agent-engine/internal/tool"
)

// Definition 引擎侧 Agent 定义（由 gRPC AgentDefinition 转换而来）
type Definition struct {
	SystemPrompt  string
	Model         string
	Temperature   float64
	ToolIDs       []int64
	KbIDs         []int64
	Mode          string // single / supervisor
	MaxIterations int
	McpServers    []string
	Workers       []WorkerDef
}

type WorkerDef struct {
	Name        string
	Description string
	Definition  *Definition
}

// Runner 单 Agent 运行时：解析工具集 -> 建立超时边界 -> 跑 ReAct 循环。
type Runner struct {
	registry       *tool.Registry
	loop           *planner.ReactLoop
	defaultModel   string
	agentTimeout   time.Duration
	confirmTimeout time.Duration
}

func NewRunner(registry *tool.Registry, loop *planner.ReactLoop, defaultModel string, agentTimeout, confirmTimeout time.Duration) *Runner {
	return &Runner{
		registry:       registry,
		loop:           loop,
		defaultModel:   defaultModel,
		agentTimeout:   agentTimeout,
		confirmTimeout: confirmTimeout,
	}
}

// RunExtras 阶段 2/3 恢复与审计相关可选参数。
type RunExtras struct {
	Checkpoints  planner.CheckpointSink
	Resume       *planner.ResumeState
	FencingToken int64
	RunID        string // 阶段 3：工具审计关联 agent_runs.id
}

// Run 执行单 Agent 会话轮次。
// budget 为多 Agent 共享 token 预算（单 Agent 传 nil）；agentName 用于事件来源标识。
func (r *Runner) Run(ctx context.Context, sessionID, agentName string, def *Definition, history []llm.Message, userMessage string, budget *planner.TokenBudget, emitter planner.Emitter, extras *RunExtras) (*planner.FinalResult, error) {
	// 单 Agent 超时边界（父 ctx 可能是多 Agent 全局 120s 或 gRPC stream ctx）
	runCtx, cancel := context.WithTimeout(ctx, r.agentTimeout)
	defer cancel()

	model := def.Model
	if model == "" {
		model = r.defaultModel
	}

	tools := r.registry.Resolve(def.ToolIDs, def.McpServers, def.KbIDs)
	runCtx = rag.WithKBIDs(runCtx, def.KbIDs)

	opts := planner.Options{
		SessionID:      sessionID,
		AgentName:      agentName,
		Model:          model,
		Temperature:    def.Temperature,
		SystemPrompt:   def.SystemPrompt,
		MaxIterations:  def.MaxIterations,
		ConfirmTimeout: r.confirmTimeout,
		TokenBudget:    budget,
	}
	if extras != nil {
		opts.Checkpoints = extras.Checkpoints
		opts.Resume = extras.Resume
		opts.FencingToken = extras.FencingToken
		opts.RunID = extras.RunID
	}

	return r.loop.Run(runCtx, opts, tools, history, userMessage, emitter)
}

// ---- 会话取消管理 ----

// SessionManager 跟踪运行中的会话，支持 CancelSession 主动终止。
type SessionManager struct {
	mu      sync.Mutex
	cancels map[string]context.CancelFunc
}

func NewSessionManager() *SessionManager {
	return &SessionManager{cancels: make(map[string]context.CancelFunc)}
}

// Track 注册会话取消函数，返回带取消能力的 ctx
func (m *SessionManager) Track(ctx context.Context, sessionID string) (context.Context, func()) {
	ctx, cancel := context.WithCancel(ctx)
	m.mu.Lock()
	m.cancels[sessionID] = cancel
	m.mu.Unlock()
	return ctx, func() {
		m.mu.Lock()
		delete(m.cancels, sessionID)
		m.mu.Unlock()
		cancel()
	}
}

// Cancel 用户主动终止会话
func (m *SessionManager) Cancel(sessionID string) bool {
	m.mu.Lock()
	cancel, ok := m.cancels[sessionID]
	m.mu.Unlock()
	if ok {
		cancel()
	}
	return ok
}

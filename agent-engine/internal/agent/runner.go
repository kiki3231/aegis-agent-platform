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

// RunnerOptions 构造 Runner 的超时与预算骨架配置。
type RunnerOptions struct {
	DefaultModel         string
	AgentTimeout         time.Duration // 单 Agent / Worker 超时
	MultiAgentTimeout    time.Duration // Supervisor 总超时
	ConfirmTimeout       time.Duration
	TokenBudgetLimit     int // Supervisor 共享 token 硬限；<=0 仅跟踪不截断
	MaxConcurrentWorkers int // <=0 默认 3
}

// Runner 运行时：解析工具集 -> Supervisor 注入 delegate_to_* -> 超时边界 -> ReAct。
type Runner struct {
	registry             *tool.Registry
	loop                 *planner.ReactLoop
	defaultModel         string
	agentTimeout         time.Duration
	multiAgentTimeout    time.Duration
	confirmTimeout       time.Duration
	tokenBudgetLimit     int
	maxConcurrentWorkers int
}

func NewRunner(registry *tool.Registry, loop *planner.ReactLoop, defaultModel string, agentTimeout, confirmTimeout time.Duration) *Runner {
	return NewRunnerWith(registry, loop, RunnerOptions{
		DefaultModel:   defaultModel,
		AgentTimeout:   agentTimeout,
		ConfirmTimeout: confirmTimeout,
	})
}

func NewRunnerWith(registry *tool.Registry, loop *planner.ReactLoop, opts RunnerOptions) *Runner {
	multi := opts.MultiAgentTimeout
	if multi <= 0 {
		multi = 2 * opts.AgentTimeout
		if multi <= 0 {
			multi = 120 * time.Second
		}
	}
	maxW := opts.MaxConcurrentWorkers
	if maxW <= 0 {
		maxW = 3
	}
	agentTO := opts.AgentTimeout
	if agentTO <= 0 {
		agentTO = 60 * time.Second
	}
	return &Runner{
		registry:             registry,
		loop:                 loop,
		defaultModel:         opts.DefaultModel,
		agentTimeout:         agentTO,
		multiAgentTimeout:    multi,
		confirmTimeout:       opts.ConfirmTimeout,
		tokenBudgetLimit:     opts.TokenBudgetLimit,
		maxConcurrentWorkers: maxW,
	}
}

// RunExtras 阶段 2/3 恢复与审计相关可选参数。
type RunExtras struct {
	Checkpoints  planner.CheckpointSink
	Resume       *planner.ResumeState
	FencingToken int64
	RunID        string
}

// Run 执行一次会话轮次。Supervisor 模式自动注入 delegate_to_*，并施加总超时/token/并发骨架。
// budget 若非 nil 则复用（测试可注入）；否则 Supervisor 自行创建共享预算。
func (r *Runner) Run(ctx context.Context, sessionID, agentName string, def *Definition, history []llm.Message, userMessage string, budget *planner.TokenBudget, emitter planner.Emitter, extras *RunExtras) (*planner.FinalResult, error) {
	allowDelegate := IsSupervisor(def)
	var limits *Limits
	if allowDelegate {
		if budget != nil {
			limits = &Limits{
				TokenBudget:          budget,
				MaxConcurrentWorkers: r.maxConcurrentWorkers,
				workerSem:            make(chan struct{}, r.maxConcurrentWorkers),
			}
		} else {
			limits = NewLimits(r.tokenBudgetLimit, r.maxConcurrentWorkers)
			budget = limits.TokenBudget
		}
		var cancel context.CancelFunc
		ctx, cancel = withDeadline(ctx, r.multiAgentTimeout)
		defer cancel()
	}
	return r.runOnce(ctx, sessionID, agentName, def, history, userMessage, budget, limits, emitter, extras, allowDelegate)
}

func (r *Runner) runOnce(
	ctx context.Context,
	sessionID, agentName string,
	def *Definition,
	history []llm.Message,
	userMessage string,
	budget *planner.TokenBudget,
	limits *Limits,
	emitter planner.Emitter,
	extras *RunExtras,
	allowDelegate bool,
) (*planner.FinalResult, error) {
	// Supervisor 顶层已在 Run 叠加 MultiAgentTimeout；此处不再用更短的 AgentTimeout 截断。
	// 单 Agent / Worker 则施加 AgentTimeout（受父 ctx deadline 约束，取较早者）。
	runCtx := ctx
	cancel := func() {}
	if !allowDelegate {
		runCtx, cancel = withDeadline(ctx, r.agentTimeout)
	}
	defer cancel()

	model := ""
	if def != nil {
		model = def.Model
	}
	if model == "" {
		model = r.defaultModel
	}

	var toolIDs []int64
	var mcpServers []string
	var kbIDs []int64
	var systemPrompt string
	var temperature float64
	var maxIter int
	var workers []WorkerDef
	if def != nil {
		toolIDs = def.ToolIDs
		mcpServers = def.McpServers
		kbIDs = def.KbIDs
		systemPrompt = def.SystemPrompt
		temperature = def.Temperature
		maxIter = def.MaxIterations
		workers = def.Workers
	}

	tools := r.registry.Resolve(toolIDs, mcpServers, kbIDs)
	runCtx = rag.WithKBIDs(runCtx, kbIDs)

	if allowDelegate {
		tools = append(tools, r.buildDelegateTools(sessionID, workers, limits, emitter, extras, true)...)
	}

	opts := planner.Options{
		SessionID:      sessionID,
		AgentName:      agentName,
		Model:          model,
		Temperature:    temperature,
		SystemPrompt:   systemPrompt,
		MaxIterations:  maxIter,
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

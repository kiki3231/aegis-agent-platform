package planner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/agent-platform/agent-engine/internal/llm"
	"github.com/agent-platform/agent-engine/internal/metrics"
	"github.com/agent-platform/agent-engine/internal/otelx"
	"github.com/agent-platform/agent-engine/internal/runstore"
	"github.com/agent-platform/agent-engine/internal/tool"
	"go.opentelemetry.io/otel/attribute"
)

// Options ReAct 循环配置
type Options struct {
	SessionID       string
	RunID           string // 阶段 3：工具审计 / 幂等键关联 agent_runs
	AgentName       string // supervisor 模式下的来源标识，单 Agent 为空
	Model           string
	Temperature     float64
	SystemPrompt    string
	MaxIterations   int
	ConfirmTimeout  time.Duration
	TokenBudget     *TokenBudget // 多 Agent 共享预算，可为 nil
	AssertOwnership func(context.Context) error

	// Checkpoints 可选：在 LLM/工具安全边界写入检查点（阶段 2）。
	Checkpoints CheckpointSink
	// FencingToken 写入检查点，供旧 owner 写入对账（由上层 lease 门控）。
	FencingToken int64
	// Resume 非 nil 时从检查点状态继续，而非重建初始消息。
	Resume *ResumeState
}

// TokenBudget 跨 Agent 共享的 token 预算（supervisor 场景硬约束；并发安全）。
type TokenBudget struct {
	Limit int
	mu    sync.Mutex
	used  int
}

func (b *TokenBudget) Add(n int) (exceeded bool) {
	if b == nil {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.used += n
	return b.Limit > 0 && b.used > b.Limit
}

// Used 返回已消耗 token（测试与观测用）。
func (b *TokenBudget) Used() int {
	if b == nil {
		return 0
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.used
}

// Exceeded 是否已超限。
func (b *TokenBudget) Exceeded() bool {
	if b == nil || b.Limit <= 0 {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.used > b.Limit
}

// FinalResult ReAct 循环结束产物
type FinalResult struct {
	Answer     string
	Iterations int
	Usage      llm.Usage
}

// ReactLoop 单 Agent ReAct 执行器（显式步骤驱动 + 检查点边界）。
type ReactLoop struct {
	llmClient  llm.Client
	executor   *tool.Executor
	ctxMgr     *ContextManager
	confirmHub *ConfirmHub
}

func NewReactLoop(llmClient llm.Client, executor *tool.Executor, ctxMgr *ContextManager, hub *ConfirmHub) *ReactLoop {
	return &ReactLoop{llmClient: llmClient, executor: executor, ctxMgr: ctxMgr, confirmHub: hub}
}

// Run 执行 ReAct 直至 final answer / 达上限 / 超时。
// 步骤：CallLLM -> ExecTools -> CallLLM ... -> Done；与 checkpoint 恢复对齐。
func (r *ReactLoop) Run(ctx context.Context, opts Options, tools []*tool.Tool, history []llm.Message, userMessage string, emitter Emitter) (*FinalResult, error) {
	maxIter := opts.MaxIterations
	if maxIter <= 0 {
		maxIter = 10
	}

	schemas := make([]llm.ToolSchema, 0, len(tools))
	toolByName := map[string]*tool.Tool{}
	for _, t := range tools {
		schemas = append(schemas, llm.ToolSchema{
			Type: "function",
			Function: llm.FunctionSchema{
				Name:        t.Def.Name,
				Description: t.Def.Description,
				Parameters:  t.SchemaAsMap(),
			},
		})
		toolByName[t.Def.Name] = t
	}

	totalUsage := llm.Usage{}
	var lastCallSig string
	repeatCount := 0
	convergedInjected := false
	var pendingTools []llm.ToolCall
	var pendingContent string
	finalAnswer := ""

	step, iter := initialStepFromResume(opts.Resume)
	var msgs []llm.Message

	if opts.Resume != nil && opts.Resume.FinalAnswer != "" {
		return &FinalResult{Answer: opts.Resume.FinalAnswer, Iterations: iter, Usage: totalUsage}, nil
	}
	if opts.Resume != nil && len(opts.Resume.Messages) > 0 {
		msgs = append([]llm.Message(nil), opts.Resume.Messages...)
		lastCallSig = opts.Resume.LastCallSig
		repeatCount = opts.Resume.RepeatCount
		convergedInjected = opts.Resume.ConvergedInjected
		pendingTools = opts.Resume.PendingToolCalls
	} else {
		msgs = make([]llm.Message, 0, len(history)+2)
		if opts.SystemPrompt != "" {
			msgs = append(msgs, llm.Message{Role: "system", Content: opts.SystemPrompt})
		}
		msgs = append(msgs, history...)
		if userMessage != "" {
			msgs = append(msgs, llm.Message{Role: "user", Content: userMessage})
		}
		step = StepCallLLM
		iter = 1
	}

	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}

		switch step {
		case StepDone:
			return &FinalResult{Answer: finalAnswer, Iterations: iter, Usage: totalUsage}, nil

		case StepCallLLM:
			if iter > maxIter {
				step = StepConverge
				continue
			}
			msgs = r.ctxMgr.Compact(ctx, opts.SessionID, msgs)
			effectiveSchemas := schemas
			if iter == maxIter && !convergedInjected {
				msgs = append(msgs, convergeMessage())
				effectiveSchemas = nil
				convergedInjected = true
			}

			if err := r.saveCheckpoint(ctx, opts.Checkpoints, runstore.CheckpointPreLLM, CheckpointPayload{
				Messages: msgs, Iteration: iter,
				LastCallSig: lastCallSig, RepeatCount: repeatCount,
				ConvergedInjected: convergedInjected, FencingToken: opts.FencingToken,
			}); err != nil {
				return nil, err
			}

			llmCtx, llmSpan := otelx.Start(ctx, otelx.SpanLLMCall,
				attribute.String("llm.model", opts.Model),
				attribute.Int("llm.iteration", iter),
			)
			llmStart := time.Now()
			resp, err := r.callLLM(llmCtx, opts, llm.Request{
				Model:       opts.Model,
				Messages:    msgs,
				Tools:       effectiveSchemas,
				Temperature: opts.Temperature,
			}, emitter)
			observeLLM(err, time.Since(llmStart).Seconds())
			otelx.End(llmSpan, err)
			if err != nil {
				return nil, fmt.Errorf("LLM 调用失败(第%d轮): %w", iter, err)
			}
			totalUsage.PromptTokens += resp.Usage.PromptTokens
			totalUsage.CompletionTokens += resp.Usage.CompletionTokens
			totalUsage.TotalTokens += resp.Usage.TotalTokens

			if opts.TokenBudget.Add(resp.Usage.TotalTokens) && !convergedInjected {
				msgs = append(msgs, convergeMessage())
				convergedInjected = true
			}

			if err := r.saveCheckpoint(ctx, opts.Checkpoints, runstore.CheckpointPostLLM, CheckpointPayload{
				Messages:  append(msgs, llm.Message{Role: "assistant", Content: resp.Content, ToolCalls: resp.ToolCalls}),
				Iteration: iter, ToolCalls: resp.ToolCalls,
				LastCallSig: lastCallSig, RepeatCount: repeatCount,
				ConvergedInjected: convergedInjected, FencingToken: opts.FencingToken,
			}); err != nil {
				return nil, err
			}

			if len(resp.ToolCalls) == 0 {
				finalAnswer = resp.Content
				step = StepDone
				continue
			}
			if resp.Content != "" {
				if err := EmitJSON(ctx, emitter, opts.SessionID, EventThought, opts.AgentName, map[string]any{
					"iteration": iter, "content": resp.Content,
				}); err != nil {
					return nil, err
				}
			}
			sig := callsSignature(resp.ToolCalls)
			if sig == lastCallSig {
				repeatCount++
			} else {
				repeatCount = 0
				lastCallSig = sig
			}
			if !messageHasAssistantToolCalls(msgs, resp.ToolCalls) {
				msgs = append(msgs, llm.Message{Role: "assistant", Content: resp.Content, ToolCalls: resp.ToolCalls})
			}
			pendingTools = resp.ToolCalls
			pendingContent = resp.Content
			step = StepExecTools

		case StepExecTools:
			if len(pendingTools) == 0 {
				step = StepCallLLM
				iter++
				continue
			}
			_ = pendingContent // 已在 CallLLM 发出 thought
			if err := r.saveCheckpoint(ctx, opts.Checkpoints, runstore.CheckpointPreTool, CheckpointPayload{
				Messages: msgs, Iteration: iter, ToolCalls: pendingTools,
				LastCallSig: lastCallSig, RepeatCount: repeatCount,
				ConvergedInjected: convergedInjected, FencingToken: opts.FencingToken,
			}); err != nil {
				return nil, err
			}

			results, err := r.executeCalls(ctx, opts, pendingTools, toolByName, emitter)
			if err != nil {
				return nil, err
			}
			msgs = append(msgs, results...)

			if err := r.saveCheckpoint(ctx, opts.Checkpoints, runstore.CheckpointPostTool, CheckpointPayload{
				Messages: msgs, Iteration: iter,
				LastCallSig: lastCallSig, RepeatCount: repeatCount,
				ConvergedInjected: convergedInjected, FencingToken: opts.FencingToken,
			}); err != nil {
				return nil, err
			}

			if repeatCount >= 2 && !convergedInjected {
				msgs = append(msgs, convergeMessage())
				convergedInjected = true
			}
			pendingTools = nil
			pendingContent = ""
			iter++
			step = StepCallLLM

		case StepConverge:
			llmCtx, llmSpan := otelx.Start(ctx, otelx.SpanLLMCall,
				attribute.String("llm.model", opts.Model),
				attribute.String("llm.phase", "converge"),
			)
			llmStart := time.Now()
			resp, err := r.callLLM(llmCtx, opts, llm.Request{
				Model:       opts.Model,
				Messages:    append(msgs, convergeMessage()),
				Temperature: opts.Temperature,
			}, emitter)
			observeLLM(err, time.Since(llmStart).Seconds())
			otelx.End(llmSpan, err)
			if err != nil {
				return nil, fmt.Errorf("收敛调用失败: %w", err)
			}
			totalUsage.PromptTokens += resp.Usage.PromptTokens
			totalUsage.CompletionTokens += resp.Usage.CompletionTokens
			totalUsage.TotalTokens += resp.Usage.TotalTokens
			opts.TokenBudget.Add(resp.Usage.TotalTokens)
			finalAnswer = resp.Content
			iter = maxIter
			step = StepDone

		default:
			return nil, fmt.Errorf("unknown react step: %s", step)
		}
	}
}

func (r *ReactLoop) callLLM(ctx context.Context, opts Options, req llm.Request, emitter Emitter) (*llm.Response, error) {
	if err := assertOwnership(ctx, opts); err != nil {
		return nil, err
	}
	streamCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	response, err := r.llmClient.Chat(streamCtx, req, func(chunk llm.StreamChunk) {
		if streamCtx.Err() != nil {
			return
		}
		if err := EmitToken(streamCtx, emitter, opts.SessionID, opts.AgentName, chunk.ContentDelta); err != nil {
			cancel(err)
		}
	})
	if cause := context.Cause(streamCtx); cause != nil {
		return nil, cause
	}
	return response, err
}

func assertOwnership(ctx context.Context, opts Options) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if opts.AssertOwnership != nil {
		return opts.AssertOwnership(ctx)
	}
	return nil
}

// executeCalls 并发执行本轮全部 tool_calls，返回 tool role 消息（保持原顺序）
func (r *ReactLoop) executeCalls(ctx context.Context, opts Options, calls []llm.ToolCall, toolByName map[string]*tool.Tool, emitter Emitter) ([]llm.Message, error) {
	results := make([]llm.Message, len(calls))
	g, gctx := errgroup.WithContext(ctx)

	for i, call := range calls {
		g.Go(func() error {
			output, err := r.executeOne(gctx, opts, call, toolByName, emitter)
			if err != nil {
				return err
			}
			results[i] = llm.Message{Role: "tool", Content: output, ToolCallID: call.ID}
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return results, nil
}

func (r *ReactLoop) executeOne(ctx context.Context, opts Options, call llm.ToolCall, toolByName map[string]*tool.Tool, emitter Emitter) (string, error) {
	if err := assertOwnership(ctx, opts); err != nil {
		return "", err
	}
	args := json.RawMessage(call.Function.Arguments)
	if err := EmitJSON(ctx, emitter, opts.SessionID, EventToolCall, opts.AgentName, map[string]any{
		"call_id": call.ID, "tool": call.Function.Name, "arguments": args,
	}); err != nil {
		return "", err
	}

	t, ok := toolByName[call.Function.Name]
	if !ok {
		msg := fmt.Sprintf(`{"error":"工具 %s 不存在，请从可用工具中选择"}`, call.Function.Name)
		return msg, r.emitToolResult(ctx, opts, call, msg, "工具不存在", 0, emitter)
	}

	if t.Def.RequiresConfirmation {
		timeout := opts.ConfirmTimeout
		if timeout <= 0 {
			timeout = 60 * time.Second
		}
		decision, err := r.confirmHub.request(ctx, opts.SessionID, call.ID, timeout, func() error {
			return EmitJSON(ctx, emitter, opts.SessionID, EventConfirmRequest, opts.AgentName, map[string]any{
				"call_id": call.ID, "tool": call.Function.Name, "arguments": args,
				"timeout_seconds": int(timeout.Seconds()),
			})
		})
		if err != nil {
			return "", err
		}
		if !decision.Approved {
			msg := fmt.Sprintf(`{"denied":true,"reason":%q}`, "用户拒绝执行: "+decision.Reason)
			return msg, r.emitToolResult(ctx, opts, call, msg, "用户拒绝", 0, emitter)
		}
	}

	if err := assertOwnership(ctx, opts); err != nil {
		return "", err
	}
	// span 不含工具参数原文（避免密钥进入 trace）
	toolCtx, toolSpan := otelx.Start(ctx, otelx.SpanToolCall,
		attribute.String("tool.name", call.Function.Name),
		attribute.String("tool.call_id", call.ID),
	)
	toolStart := time.Now()
	res := r.executor.ExecuteCall(toolCtx, tool.CallMeta{
		SessionID: opts.SessionID,
		RunID:     opts.RunID,
		CallID:    call.ID,
	}, t, args)
	toolDur := time.Since(toolStart).Seconds()
	otelx.End(toolSpan, res.Err)
	if res.Err != nil {
		metrics.ToolCalls.WithLabelValues("error").Inc()
		metrics.ToolCallDuration.WithLabelValues("error").Observe(toolDur)
	} else {
		metrics.ToolCalls.WithLabelValues("ok").Inc()
		metrics.ToolCallDuration.WithLabelValues("ok").Observe(toolDur)
	}
	errStr := ""
	if res.Err != nil {
		errStr = res.Err.Error()
	}
	return res.Output, r.emitToolResult(ctx, opts, call, res.Output, errStr, res.DurationMs, emitter)
}

func (r *ReactLoop) emitToolResult(ctx context.Context, opts Options, call llm.ToolCall, result, errStr string, durationMs int64, emitter Emitter) error {
	return EmitJSON(ctx, emitter, opts.SessionID, EventToolResult, opts.AgentName, map[string]any{
		"call_id": call.ID, "tool": call.Function.Name,
		"result": clip(result, 2000), "error": errStr, "duration_ms": durationMs,
	})
}

func convergeMessage() llm.Message {
	return llm.Message{
		Role:    "user",
		Content: "（系统注入）请立即基于已有信息给出最终回答，不要再调用任何工具。如信息不足请说明缺什么。",
	}
}

func messageHasAssistantToolCalls(msgs []llm.Message, calls []llm.ToolCall) bool {
	if len(msgs) == 0 || len(calls) == 0 {
		return false
	}
	last := msgs[len(msgs)-1]
	if last.Role != "assistant" || len(last.ToolCalls) != len(calls) {
		return false
	}
	return callsSignature(last.ToolCalls) == callsSignature(calls)
}

func observeLLM(err error, seconds float64) {
	label := "ok"
	if err != nil {
		label = "error"
	}
	metrics.LLMCalls.WithLabelValues(label).Inc()
	metrics.LLMCallDuration.WithLabelValues(label).Observe(seconds)
}

func callsSignature(calls []llm.ToolCall) string {
	h := sha256.New()
	for _, c := range calls {
		h.Write([]byte(c.Function.Name))
		h.Write([]byte{0})
		h.Write([]byte(c.Function.Arguments))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

var ErrMaxIterations = errors.New("达到最大循环次数")

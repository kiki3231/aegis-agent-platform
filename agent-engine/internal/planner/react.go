package planner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/agent-platform/agent-engine/internal/llm"
	"github.com/agent-platform/agent-engine/internal/tool"
)

// Options ReAct 循环配置
type Options struct {
	SessionID      string
	AgentName      string // supervisor 模式下的来源标识，单 Agent 为空
	Model          string
	Temperature    float64
	SystemPrompt   string
	MaxIterations  int
	ConfirmTimeout time.Duration
	TokenBudget    *TokenBudget // 多 Agent 共享预算，可为 nil

	// Checkpoints 可选：在 LLM/工具安全边界写入检查点（阶段 2）。
	Checkpoints CheckpointSink
	// FencingToken 写入检查点，供旧 owner 写入对账（由上层 lease 门控）。
	FencingToken int64
	// Resume 非 nil 时从检查点状态继续，而非重建初始消息。
	Resume *ResumeState
}

// TokenBudget 跨 Agent 共享的 token 预算（supervisor 场景硬约束）
type TokenBudget struct {
	Limit int
	used  int
}

func (b *TokenBudget) Add(n int) (exceeded bool) {
	if b == nil {
		return false
	}
	b.used += n
	return b.Limit > 0 && b.used > b.Limit
}

// FinalResult ReAct 循环结束产物
type FinalResult struct {
	Answer     string
	Iterations int
	Usage      llm.Usage
}

// ReactLoop 单 Agent ReAct 执行器
type ReactLoop struct {
	llmClient  llm.Client
	executor   *tool.Executor
	ctxMgr     *ContextManager
	confirmHub *ConfirmHub
}

func NewReactLoop(llmClient llm.Client, executor *tool.Executor, ctxMgr *ContextManager, hub *ConfirmHub) *ReactLoop {
	return &ReactLoop{llmClient: llmClient, executor: executor, ctxMgr: ctxMgr, confirmHub: hub}
}

// Run 执行 ReAct 循环直至 final answer / 达上限 / 超时。
// 过程事件通过 emitter 实时发射；返回最终结果。
//
// 可靠性设计（文档 5.5）：
//   - max_iterations 上限，最后一次注入收敛指令；
//   - 相同 tool_call（工具名+参数哈希）连续重复 2 次 -> 判定循环，注入收敛指令；
//   - 工具并发执行（errgroup），各自独立超时；
//   - ctx 级联取消：全局超时/用户取消传导到所有下游。
func (r *ReactLoop) Run(ctx context.Context, opts Options, tools []*tool.Tool, history []llm.Message, userMessage string, emitter Emitter) (*FinalResult, error) {
	maxIter := opts.MaxIterations
	if maxIter <= 0 {
		maxIter = 10
	}

	// function calling 工具声明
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
	startIter := 1
	var pendingTools []llm.ToolCall
	skipLLMOnce := false

	var msgs []llm.Message
	if opts.Resume != nil && opts.Resume.FinalAnswer != "" {
		return &FinalResult{Answer: opts.Resume.FinalAnswer, Iterations: opts.Resume.NextIteration, Usage: totalUsage}, nil
	}
	if opts.Resume != nil && len(opts.Resume.Messages) > 0 {
		msgs = append([]llm.Message(nil), opts.Resume.Messages...)
		lastCallSig = opts.Resume.LastCallSig
		repeatCount = opts.Resume.RepeatCount
		convergedInjected = opts.Resume.ConvergedInjected
		if opts.Resume.NextIteration > 0 {
			startIter = opts.Resume.NextIteration
		}
		if opts.Resume.SkipLLM {
			skipLLMOnce = true
			pendingTools = opts.Resume.PendingToolCalls
		}
	} else {
		msgs = make([]llm.Message, 0, len(history)+2)
		if opts.SystemPrompt != "" {
			msgs = append(msgs, llm.Message{Role: "system", Content: opts.SystemPrompt})
		}
		msgs = append(msgs, history...)
		if userMessage != "" {
			msgs = append(msgs, llm.Message{Role: "user", Content: userMessage})
		}
	}

	for iter := startIter; iter <= maxIter; iter++ {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}

		var resp *llm.Response
		if skipLLMOnce {
			skipLLMOnce = false
			resp = &llm.Response{ToolCalls: pendingTools}
			pendingTools = nil
		} else {
			// a. 上下文预算管理
			msgs = r.ctxMgr.Compact(ctx, opts.SessionID, msgs)

			// 最后一轮：注入收敛指令，禁用工具强制作答
			effectiveSchemas := schemas
			if iter == maxIter && !convergedInjected {
				msgs = append(msgs, convergeMessage())
				effectiveSchemas = nil
				convergedInjected = true
			}

			r.saveCheckpoint(ctx, opts.Checkpoints, "pre_llm", CheckpointPayload{
				Messages: msgs, Iteration: iter,
				LastCallSig: lastCallSig, RepeatCount: repeatCount,
				ConvergedInjected: convergedInjected, FencingToken: opts.FencingToken,
			})

			// b. 调 LLM。流式回调只在可能是 final answer 时向外吐 token
			onChunk := func(c llm.StreamChunk) {
				_ = EmitJSON(ctx, emitter, opts.SessionID, EventToken, opts.AgentName, map[string]string{"content": c.ContentDelta})
			}
			var err error
			resp, err = r.llmClient.Chat(ctx, llm.Request{
				Model:       opts.Model,
				Messages:    msgs,
				Tools:       effectiveSchemas,
				Temperature: opts.Temperature,
			}, onChunk)
			if err != nil {
				return nil, fmt.Errorf("LLM 调用失败(第%d轮): %w", iter, err)
			}
			totalUsage.PromptTokens += resp.Usage.PromptTokens
			totalUsage.CompletionTokens += resp.Usage.CompletionTokens
			totalUsage.TotalTokens += resp.Usage.TotalTokens

			// 多 Agent 总预算硬约束
			if opts.TokenBudget.Add(resp.Usage.TotalTokens) && !convergedInjected {
				msgs = append(msgs, convergeMessage())
				convergedInjected = true
			}

			r.saveCheckpoint(ctx, opts.Checkpoints, "post_llm", CheckpointPayload{
				Messages:  append(msgs, llm.Message{Role: "assistant", Content: resp.Content, ToolCalls: resp.ToolCalls}),
				Iteration: iter, ToolCalls: resp.ToolCalls,
				LastCallSig: lastCallSig, RepeatCount: repeatCount,
				ConvergedInjected: convergedInjected, FencingToken: opts.FencingToken,
			})
		}

		// d. final answer：结束
		if len(resp.ToolCalls) == 0 {
			return &FinalResult{Answer: resp.Content, Iterations: iter, Usage: totalUsage}, nil
		}

		// 有思考文本时发 thought 事件
		if resp.Content != "" {
			_ = EmitJSON(ctx, emitter, opts.SessionID, EventThought, opts.AgentName, map[string]any{
				"iteration": iter, "content": resp.Content,
			})
		}

		// 死循环检测：相同 tool_call 连续重复
		sig := callsSignature(resp.ToolCalls)
		if sig == lastCallSig {
			repeatCount++
		} else {
			repeatCount = 0
			lastCallSig = sig
		}

		// assistant 消息（带 tool_calls）入上下文（恢复路径可能已包含）
		if !messageHasAssistantToolCalls(msgs, resp.ToolCalls) {
			msgs = append(msgs, llm.Message{Role: "assistant", Content: resp.Content, ToolCalls: resp.ToolCalls})
		}

		r.saveCheckpoint(ctx, opts.Checkpoints, "pre_tool", CheckpointPayload{
			Messages: msgs, Iteration: iter, ToolCalls: resp.ToolCalls,
			LastCallSig: lastCallSig, RepeatCount: repeatCount,
			ConvergedInjected: convergedInjected, FencingToken: opts.FencingToken,
		})

		// c. 并发执行工具
		results, err := r.executeCalls(ctx, opts, resp.ToolCalls, toolByName, emitter)
		if err != nil {
			return nil, err
		}
		msgs = append(msgs, results...)

		r.saveCheckpoint(ctx, opts.Checkpoints, "post_tool", CheckpointPayload{
			Messages: msgs, Iteration: iter,
			LastCallSig: lastCallSig, RepeatCount: repeatCount,
			ConvergedInjected: convergedInjected, FencingToken: opts.FencingToken,
		})

		// 重复 2 次即注入收敛指令（下一轮禁不了工具，但强指令通常足够）
		if repeatCount >= 2 && !convergedInjected {
			msgs = append(msgs, convergeMessage())
			convergedInjected = true
		}
	}

	// 达上限仍未终止：收敛指令已在最后一轮注入并强制无工具作答过；
	// 走到这里说明异常，直接兜底再调一次（无工具）
	resp, err := r.llmClient.Chat(ctx, llm.Request{
		Model:       opts.Model,
		Messages:    append(msgs, convergeMessage()),
		Temperature: opts.Temperature,
	}, func(c llm.StreamChunk) {
		_ = EmitJSON(ctx, emitter, opts.SessionID, EventToken, opts.AgentName, map[string]string{"content": c.ContentDelta})
	})
	if err != nil {
		return nil, fmt.Errorf("收敛调用失败: %w", err)
	}
	totalUsage.TotalTokens += resp.Usage.TotalTokens
	return &FinalResult{Answer: resp.Content, Iterations: maxIter, Usage: totalUsage}, nil
}

// executeCalls 并发执行本轮全部 tool_calls，返回 tool role 消息（保持原顺序）
func (r *ReactLoop) executeCalls(ctx context.Context, opts Options, calls []llm.ToolCall, toolByName map[string]*tool.Tool, emitter Emitter) ([]llm.Message, error) {
	results := make([]llm.Message, len(calls))
	g, gctx := errgroup.WithContext(ctx)

	for i, call := range calls {
		g.Go(func() error {
			output := r.executeOne(gctx, opts, call, toolByName, emitter)
			results[i] = llm.Message{Role: "tool", Content: output, ToolCallID: call.ID}
			return nil // 工具失败不终止循环，错误已包装进 observation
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

func (r *ReactLoop) executeOne(ctx context.Context, opts Options, call llm.ToolCall, toolByName map[string]*tool.Tool, emitter Emitter) string {
	args := json.RawMessage(call.Function.Arguments)
	_ = EmitJSON(ctx, emitter, opts.SessionID, EventToolCall, opts.AgentName, map[string]any{
		"call_id": call.ID, "tool": call.Function.Name, "arguments": args,
	})

	t, ok := toolByName[call.Function.Name]
	if !ok {
		msg := fmt.Sprintf(`{"error":"工具 %s 不存在，请从可用工具中选择"}`, call.Function.Name)
		r.emitToolResult(ctx, opts, call, msg, "工具不存在", 0, emitter)
		return msg
	}

	// 危险操作 human-in-the-loop
	if t.Def.RequiresConfirmation {
		timeout := opts.ConfirmTimeout
		if timeout <= 0 {
			timeout = 60 * time.Second
		}
		_ = EmitJSON(ctx, emitter, opts.SessionID, EventConfirmRequest, opts.AgentName, map[string]any{
			"call_id": call.ID, "tool": call.Function.Name, "arguments": args,
			"timeout_seconds": int(timeout.Seconds()),
		})
		decision := r.confirmHub.Wait(ctx, opts.SessionID, call.ID, timeout)
		if !decision.Approved {
			msg := fmt.Sprintf(`{"denied":true,"reason":%q}`, "用户拒绝执行: "+decision.Reason)
			r.emitToolResult(ctx, opts, call, msg, "用户拒绝", 0, emitter)
			return msg
		}
	}

	res := r.executor.Execute(ctx, opts.SessionID, t, args)
	errStr := ""
	if res.Err != nil {
		errStr = res.Err.Error()
	}
	r.emitToolResult(ctx, opts, call, res.Output, errStr, res.DurationMs, emitter)
	return res.Output
}

func (r *ReactLoop) emitToolResult(ctx context.Context, opts Options, call llm.ToolCall, result, errStr string, durationMs int64, emitter Emitter) {
	_ = EmitJSON(ctx, emitter, opts.SessionID, EventToolResult, opts.AgentName, map[string]any{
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

// messageHasAssistantToolCalls 判断 msgs 末尾是否已包含相同 tool_calls 的 assistant 消息（恢复去重）。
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

// callsSignature 工具名+参数哈希，用于重复调用检测
func callsSignature(calls []llm.ToolCall) string {
	h := sha256.New()
	for _, c := range calls {
		h.Write([]byte(c.Function.Name))
		h.Write([]byte(c.Function.Arguments))
	}
	return hex.EncodeToString(h.Sum(nil))
}

var ErrMaxIterations = errors.New("达到最大循环次数")

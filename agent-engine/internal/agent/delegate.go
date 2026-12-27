package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/agent-platform/agent-engine/internal/planner"
	"github.com/agent-platform/agent-engine/internal/tool"
)

const delegatePrefix = "delegate_to_"

// IsSupervisor 判断是否应按 Supervisor 模式注入委派工具。
func IsSupervisor(def *Definition) bool {
	if def == nil {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(def.Mode), "supervisor") {
		return true
	}
	return len(def.Workers) > 0
}

// DelegateToolName 返回 Worker 对应的工具名。
func DelegateToolName(workerName string) string {
	name := strings.TrimSpace(workerName)
	if strings.HasPrefix(name, delegatePrefix) {
		return name
	}
	return delegatePrefix + name
}

// DelegateObservation Worker 委派结果的结构化 observation（失败也走 observation，不抛给 ReAct 中断）。
type DelegateObservation struct {
	Status     string `json:"status"` // ok | error
	Worker     string `json:"worker"`
	Answer     string `json:"answer,omitempty"`
	ErrorCode  string `json:"error_code,omitempty"`
	Error      string `json:"error,omitempty"`
	Iterations int    `json:"iterations,omitempty"`
	TokenUsage *struct {
		Prompt     int `json:"prompt,omitempty"`
		Completion int `json:"completion,omitempty"`
		Total      int `json:"total,omitempty"`
	} `json:"token_usage,omitempty"`
	DurationMs int64 `json:"duration_ms,omitempty"`
}

// buildDelegateTools 将 Worker 暴露为 delegate_to_xxx 工具。
// allowDelegate=false 时返回 nil（Worker 禁止再委派）。
func (r *Runner) buildDelegateTools(sessionID string, workers []WorkerDef, limits *Limits, emitter planner.Emitter, extras *RunExtras, allowDelegate bool) []*tool.Tool {
	if !allowDelegate || len(workers) == 0 {
		return nil
	}
	out := make([]*tool.Tool, 0, len(workers))
	for _, w := range workers {
		w := w
		if strings.TrimSpace(w.Name) == "" || w.Definition == nil {
			continue
		}
		name := DelegateToolName(w.Name)
		desc := w.Description
		if desc == "" {
			desc = fmt.Sprintf("将子任务委派给 Worker %s", w.Name)
		}
		schema, _ := json.Marshal(map[string]any{
			"type": "object",
			"properties": map[string]any{
				"task": map[string]any{
					"type":        "string",
					"description": "委派给该 Worker 的任务描述（完整、自包含）",
				},
			},
			"required": []string{"task"},
		})
		workerName := w.Name
		workerDef := sanitizeWorkerDef(w.Definition)
		timeoutMs := int(r.agentTimeout.Milliseconds())
		if timeoutMs <= 0 {
			timeoutMs = 60000
		}
		out = append(out, &tool.Tool{
			Def: tool.Definition{
				Name:        name,
				Description: desc,
				Type:        "builtin",
				Schema:      schema,
				TimeoutMs:   timeoutMs,
				ReadOnly:    true,
			},
			Handler: func(ctx context.Context, arguments json.RawMessage) (string, error) {
				return r.runDelegatedWorker(ctx, sessionID, workerName, workerDef, arguments, limits, emitter, extras)
			},
		})
	}
	return out
}

// sanitizeWorkerDef 强制单层：Worker 一律 single，清空 Workers，禁止嵌套委派。
func sanitizeWorkerDef(def *Definition) *Definition {
	if def == nil {
		return &Definition{Mode: "single"}
	}
	cp := *def
	cp.Mode = "single"
	cp.Workers = nil
	return &cp
}

type delegateArgs struct {
	Task string `json:"task"`
}

func (r *Runner) runDelegatedWorker(
	ctx context.Context,
	sessionID, workerName string,
	workerDef *Definition,
	arguments json.RawMessage,
	limits *Limits,
	emitter planner.Emitter,
	extras *RunExtras,
) (string, error) {
	start := time.Now()
	var args delegateArgs
	if err := json.Unmarshal(arguments, &args); err != nil || strings.TrimSpace(args.Task) == "" {
		return encodeObservation(DelegateObservation{
			Status: "error", Worker: workerName,
			ErrorCode: "invalid_arguments", Error: "task 参数必填",
			DurationMs: time.Since(start).Milliseconds(),
		}), nil
	}
	if limits != nil && limits.TokenBudget != nil && limits.TokenBudget.Exceeded() {
		return encodeObservation(DelegateObservation{
			Status: "error", Worker: workerName,
			ErrorCode: "token_budget_exceeded", Error: "共享 token 预算已耗尽，拒绝启动 Worker",
			DurationMs: time.Since(start).Milliseconds(),
		}), nil
	}
	if err := limits.AcquireWorker(ctx); err != nil {
		return encodeObservation(DelegateObservation{
			Status: "error", Worker: workerName,
			ErrorCode: "worker_slot_unavailable", Error: err.Error(),
			DurationMs: time.Since(start).Milliseconds(),
		}), nil
	}
	defer limits.ReleaseWorker()

	var budget *planner.TokenBudget
	if limits != nil {
		budget = limits.TokenBudget
	}

	// Worker 独立上下文：不继承 Supervisor 历史，不共享 Supervisor 的 Checkpoints/Resume，避免检查点互踩与恢复串台。
	// 仅透传 RunID 供工具审计关联；allowDelegate=false 禁止再注入 delegate_to_*。
	var workerExtras *RunExtras
	if extras != nil {
		workerExtras = &RunExtras{RunID: extras.RunID, FencingToken: extras.FencingToken, AssertOwnership: extras.AssertOwnership}
	}
	result, err := r.runOnce(ctx, sessionID, workerName, workerDef, nil, args.Task, budget, limits, emitter, workerExtras, false)
	obs := DelegateObservation{
		Worker:     workerName,
		DurationMs: time.Since(start).Milliseconds(),
	}
	if err != nil {
		obs.Status = "error"
		obs.ErrorCode = classifyWorkerError(ctx, err)
		obs.Error = err.Error()
		return encodeObservation(obs), nil
	}
	obs.Status = "ok"
	if result != nil {
		obs.Answer = result.Answer
		obs.Iterations = result.Iterations
		if result.Usage.TotalTokens > 0 || result.Usage.PromptTokens > 0 || result.Usage.CompletionTokens > 0 {
			obs.TokenUsage = &struct {
				Prompt     int `json:"prompt,omitempty"`
				Completion int `json:"completion,omitempty"`
				Total      int `json:"total,omitempty"`
			}{
				Prompt:     result.Usage.PromptTokens,
				Completion: result.Usage.CompletionTokens,
				Total:      result.Usage.TotalTokens,
			}
		}
	}
	return encodeObservation(obs), nil
}

func classifyWorkerError(ctx context.Context, err error) string {
	if err == nil {
		return ""
	}
	if ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return "worker_timeout_or_cancelled"
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "超时") || strings.Contains(msg, "timeout") || strings.Contains(msg, "deadline") {
		return "worker_timeout_or_cancelled"
	}
	return "worker_failed"
}

func encodeObservation(obs DelegateObservation) string {
	b, err := json.Marshal(obs)
	if err != nil {
		return `{"status":"error","error_code":"marshal_failed","error":"observation encode failed"}`
	}
	return string(b)
}

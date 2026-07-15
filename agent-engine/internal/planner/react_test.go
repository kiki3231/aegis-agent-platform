package planner

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/agent-platform/agent-engine/internal/llm"
	"github.com/agent-platform/agent-engine/internal/tool"
	"github.com/agent-platform/agent-engine/internal/tool/builtin"
)

// scriptedLLM 按脚本逐轮返回，模拟 LLM 决策序列
type scriptedLLM struct {
	mu    sync.Mutex
	steps []llm.Response
	calls int
}

func (s *scriptedLLM) Chat(_ context.Context, _ llm.Request, onChunk func(llm.StreamChunk)) (*llm.Response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := s.calls
	if idx >= len(s.steps) {
		idx = len(s.steps) - 1
	}
	s.calls++
	resp := s.steps[idx]
	if onChunk != nil && resp.Content != "" && len(resp.ToolCalls) == 0 {
		onChunk(llm.StreamChunk{ContentDelta: resp.Content})
	}
	return &resp, nil
}

func newTestLoop(client llm.Client) (*ReactLoop, *ConfirmHub) {
	hub := NewConfirmHub()
	exec := tool.NewExecutor(tool.LogAuditor{}, 5*time.Second)
	cm := NewContextManager(24000, 0.7, nil)
	return NewReactLoop(client, exec, cm, hub), hub
}

func calcTool() *tool.Tool {
	defs := tool.BuiltinDefinitions()
	return &tool.Tool{Def: defs[0], Handler: builtin.Calculator}
}

func collectEvents() (Emitter, *[]Event) {
	var mu sync.Mutex
	events := &[]Event{}
	em := EmitterFunc(func(_ context.Context, e Event) error {
		mu.Lock()
		defer mu.Unlock()
		*events = append(*events, e)
		return nil
	})
	return em, events
}

func TestReactToolCallThenAnswer(t *testing.T) {
	args, _ := json.Marshal(map[string]string{"expression": "6*7"})
	client := &scriptedLLM{steps: []llm.Response{
		{ToolCalls: []llm.ToolCall{{ID: "c1", Type: "function", Function: llm.FunctionCall{Name: "calculator", Arguments: string(args)}}}},
		{Content: "答案是 42"},
	}}
	loop, _ := newTestLoop(client)
	em, events := collectEvents()

	res, err := loop.Run(context.Background(), Options{SessionID: "s1", Model: "test", MaxIterations: 5},
		[]*tool.Tool{calcTool()}, nil, "算 6*7", em)
	if err != nil {
		t.Fatal(err)
	}
	if res.Answer != "答案是 42" || res.Iterations != 2 {
		t.Fatalf("结果不符: %+v", res)
	}

	var types []EventType
	for _, e := range *events {
		types = append(types, e.Type)
	}
	// 期望包含 tool_call、tool_result、token
	want := map[EventType]bool{EventToolCall: false, EventToolResult: false, EventToken: false}
	for _, tp := range types {
		if _, ok := want[tp]; ok {
			want[tp] = true
		}
	}
	for k, seen := range want {
		if !seen {
			t.Errorf("缺少事件 %s, 实际: %v", k, types)
		}
	}
}

func TestReactRepeatedCallConverges(t *testing.T) {
	args, _ := json.Marshal(map[string]string{"expression": "1+1"})
	sameCall := llm.Response{ToolCalls: []llm.ToolCall{{ID: "cx", Type: "function", Function: llm.FunctionCall{Name: "calculator", Arguments: string(args)}}}}
	// 永远重复同一调用的"失控" LLM，最后一步给答案（收敛指令注入后 steps 越界取最后一个）
	client := &scriptedLLM{steps: []llm.Response{sameCall, sameCall, sameCall, sameCall, {Content: "收敛了"}}}
	loop, _ := newTestLoop(client)
	em, _ := collectEvents()

	res, err := loop.Run(context.Background(), Options{SessionID: "s2", Model: "test", MaxIterations: 8},
		[]*tool.Tool{calcTool()}, nil, "算 1+1", em)
	if err != nil {
		t.Fatal(err)
	}
	if res.Answer != "收敛了" {
		t.Fatalf("应被收敛指令终止, got %+v", res)
	}
	// 重复检测在第 3 次相同调用后注入收敛，第 5 轮就该拿到答案，远小于 max
	if res.Iterations > 6 {
		t.Errorf("收敛过慢: %d 轮", res.Iterations)
	}
}

func TestReactMaxIterationsForcedAnswer(t *testing.T) {
	// 每轮换不同参数，绕过重复检测，验证 max_iterations 最后一轮禁工具强制作答
	mkCall := func(expr string) llm.Response {
		a, _ := json.Marshal(map[string]string{"expression": expr})
		return llm.Response{ToolCalls: []llm.ToolCall{{ID: "c-" + expr, Type: "function", Function: llm.FunctionCall{Name: "calculator", Arguments: string(a)}}}}
	}
	client := &scriptedLLM{steps: []llm.Response{
		mkCall("1+1"), mkCall("2+2"), {Content: "最终答案"},
	}}
	loop, _ := newTestLoop(client)
	em, _ := collectEvents()

	res, err := loop.Run(context.Background(), Options{SessionID: "s3", Model: "test", MaxIterations: 3},
		[]*tool.Tool{calcTool()}, nil, "连续算", em)
	if err != nil {
		t.Fatal(err)
	}
	if res.Answer != "最终答案" {
		t.Fatalf("应在最后一轮强制作答: %+v", res)
	}
}

func TestConfirmDenied(t *testing.T) {
	args, _ := json.Marshal(map[string]string{"expression": "1+1"})
	client := &scriptedLLM{steps: []llm.Response{
		{ToolCalls: []llm.ToolCall{{ID: "c1", Type: "function", Function: llm.FunctionCall{Name: "calculator", Arguments: string(args)}}}},
		{Content: "好的，不执行了"},
	}}
	loop, hub := newTestLoop(client)

	dangerous := calcTool()
	dangerous.Def.RequiresConfirmation = true

	var confirmSeen bool
	em := EmitterFunc(func(_ context.Context, e Event) error {
		if e.Type == EventConfirmRequest {
			confirmSeen = true
			var payload struct {
				CallID string `json:"call_id"`
			}
			_ = json.Unmarshal(e.Data, &payload)
			go hub.Resolve("s4", payload.CallID, ConfirmDecision{Approved: false, Reason: "测试拒绝"})
		}
		return nil
	})

	res, err := loop.Run(context.Background(), Options{SessionID: "s4", Model: "test", MaxIterations: 5, ConfirmTimeout: 2 * time.Second},
		[]*tool.Tool{dangerous}, nil, "算 1+1", em)
	if err != nil {
		t.Fatal(err)
	}
	if !confirmSeen {
		t.Fatal("未发出 confirm_request 事件")
	}
	if res.Answer != "好的，不执行了" {
		t.Fatalf("拒绝后应继续循环给出回答: %+v", res)
	}
}

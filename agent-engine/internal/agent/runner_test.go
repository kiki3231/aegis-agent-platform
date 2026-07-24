package agent

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agent-platform/agent-engine/internal/llm"
	"github.com/agent-platform/agent-engine/internal/planner"
	"github.com/agent-platform/agent-engine/internal/tool"
	"github.com/agent-platform/agent-engine/internal/tool/builtin"
)

// recordingLLM 记录每次 Chat 收到的 tools / messages，并按脚本返回。
type recordingLLM struct {
	mu       sync.Mutex
	steps    []llm.Response
	calls    int
	toolSets [][]string
	msgs     [][]llm.Message
}

func (s *recordingLLM) Chat(_ context.Context, req llm.Request, onChunk func(llm.StreamChunk)) (*llm.Response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	names := make([]string, 0, len(req.Tools))
	for _, t := range req.Tools {
		names = append(names, t.Function.Name)
	}
	s.toolSets = append(s.toolSets, names)
	cp := append([]llm.Message(nil), req.Messages...)
	s.msgs = append(s.msgs, cp)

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

func (s *recordingLLM) firstToolSet() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.toolSets) == 0 {
		return nil
	}
	return append([]string(nil), s.toolSets[0]...)
}

func (s *recordingLLM) allToolSets() [][]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([][]string, len(s.toolSets))
	for i, ts := range s.toolSets {
		out[i] = append([]string(nil), ts...)
	}
	return out
}

func newTestRunner(client llm.Client, maxWorkers int) *Runner {
	hub := planner.NewConfirmHub()
	exec := tool.NewExecutor(tool.LogAuditor{}, 5*time.Second)
	cm := planner.NewContextManager(24000, 0.7, nil)
	loop := planner.NewReactLoop(client, exec, cm, hub)
	reg := tool.NewRegistry()
	_ = reg.RegisterBuiltins(map[string]tool.Handler{
		"calculator": builtin.Calculator,
	}, []tool.Definition{tool.BuiltinDefinitions()[0]})
	return NewRunnerWith(reg, loop, RunnerOptions{
		DefaultModel:         "test",
		AgentTimeout:         5 * time.Second,
		MultiAgentTimeout:    10 * time.Second,
		ConfirmTimeout:       time.Second,
		TokenBudgetLimit:     10000,
		MaxConcurrentWorkers: maxWorkers,
	})
}

func collectEvents() (planner.Emitter, *[]planner.Event) {
	var mu sync.Mutex
	events := &[]planner.Event{}
	em := planner.EmitterFunc(func(_ context.Context, e planner.Event) error {
		mu.Lock()
		defer mu.Unlock()
		*events = append(*events, e)
		return nil
	})
	return em, events
}

func containsName(names []string, want string) bool {
	for _, n := range names {
		if n == want {
			return true
		}
	}
	return false
}

func TestDelegateToolInjectedForSupervisor(t *testing.T) {
	args, _ := json.Marshal(map[string]string{"task": "算 1+1"})
	client := &recordingLLM{steps: []llm.Response{
		{ToolCalls: []llm.ToolCall{{ID: "d1", Type: "function", Function: llm.FunctionCall{Name: "delegate_to_math", Arguments: string(args)}}}},
		{Content: "supervisor 汇总：2"},
	}}
	// Worker 的 LLM 与 Supervisor 共用同一 client：第二轮是 worker，第三轮是 supervisor 收尾。
	// 为简化：worker 直接给答案（scripted 按 calls 递增）。
	client.steps = []llm.Response{
		{ToolCalls: []llm.ToolCall{{ID: "d1", Type: "function", Function: llm.FunctionCall{Name: "delegate_to_math", Arguments: string(args)}}}},
		{Content: "2"}, // worker
		{Content: "汇总：2"},
	}
	runner := newTestRunner(client, 2)
	em, _ := collectEvents()

	def := &Definition{
		Mode:          "supervisor",
		SystemPrompt:  "你是 supervisor",
		MaxIterations: 5,
		Workers: []WorkerDef{{
			Name:        "math",
			Description: "数学助手",
			Definition: &Definition{
				SystemPrompt:  "你是数学 worker",
				MaxIterations: 3,
			},
		}},
	}

	res, err := runner.Run(context.Background(), "s-sup", "", def, nil, "请委派计算", nil, em, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Answer != "汇总：2" {
		t.Fatalf("unexpected answer: %+v", res)
	}
	first := client.firstToolSet()
	if !containsName(first, "delegate_to_math") {
		t.Fatalf("supervisor 应注入 delegate_to_math, tools=%v", first)
	}
}

func TestWorkerCannotRedelegate(t *testing.T) {
	args, _ := json.Marshal(map[string]string{"task": "嵌套测试"})
	client := &recordingLLM{steps: []llm.Response{
		{ToolCalls: []llm.ToolCall{{ID: "d1", Type: "function", Function: llm.FunctionCall{Name: "delegate_to_outer", Arguments: string(args)}}}},
		{Content: "worker 完成"},
		{Content: "supervisor 完成"},
	}}
	runner := newTestRunner(client, 2)
	em, _ := collectEvents()

	// Worker 定义故意带 mode=supervisor + workers，运行时必须被剥离。
	def := &Definition{
		Mode:          "supervisor",
		MaxIterations: 5,
		Workers: []WorkerDef{{
			Name: "outer",
			Definition: &Definition{
				Mode:          "supervisor",
				MaxIterations: 3,
				Workers: []WorkerDef{{
					Name: "nested",
					Definition: &Definition{
						SystemPrompt:  "不应被暴露",
						MaxIterations: 2,
					},
				}},
			},
		}},
	}

	if _, err := runner.Run(context.Background(), "s-nest", "", def, nil, "go", nil, em, nil); err != nil {
		t.Fatal(err)
	}

	sets := client.allToolSets()
	if len(sets) < 2 {
		t.Fatalf("期望至少 supervisor+worker 两轮 LLM, got %d", len(sets))
	}
	// 第 0 轮：supervisor，应有 delegate_to_outer
	if !containsName(sets[0], "delegate_to_outer") {
		t.Fatalf("supervisor tools=%v", sets[0])
	}
	// 第 1 轮：worker，禁止出现任何 delegate_to_*
	for _, name := range sets[1] {
		if strings.HasPrefix(name, "delegate_to_") {
			t.Fatalf("worker 禁止再委派，但仍暴露 %s; tools=%v", name, sets[1])
		}
	}
}

func TestWorkerIndependentContext(t *testing.T) {
	args, _ := json.Marshal(map[string]string{"task": "仅此任务"})
	client := &recordingLLM{steps: []llm.Response{
		{ToolCalls: []llm.ToolCall{{ID: "d1", Type: "function", Function: llm.FunctionCall{Name: "delegate_to_w", Arguments: string(args)}}}},
		{Content: "worker-answer"},
		{Content: "done"},
	}}
	runner := newTestRunner(client, 2)
	em, _ := collectEvents()

	history := []llm.Message{
		{Role: "user", Content: "supervisor-secret-history"},
		{Role: "assistant", Content: "我记得秘密"},
	}
	def := &Definition{
		Mode:          "supervisor",
		SystemPrompt:  "sup-system",
		MaxIterations: 5,
		Workers: []WorkerDef{{
			Name: "w",
			Definition: &Definition{
				SystemPrompt:  "worker-system",
				MaxIterations: 3,
			},
		}},
	}

	if _, err := runner.Run(context.Background(), "s-ctx", "", def, history, "用户新问题", nil, em, nil); err != nil {
		t.Fatal(err)
	}

	client.mu.Lock()
	defer client.mu.Unlock()
	if len(client.msgs) < 2 {
		t.Fatalf("期望 worker LLM 被调用, calls=%d", len(client.msgs))
	}
	workerMsgs := client.msgs[1]
	joined := ""
	for _, m := range workerMsgs {
		joined += m.Content + "\n"
	}
	if strings.Contains(joined, "supervisor-secret-history") || strings.Contains(joined, "我记得秘密") || strings.Contains(joined, "用户新问题") {
		t.Fatalf("worker 不应继承 supervisor 历史: %q", joined)
	}
	if !strings.Contains(joined, "仅此任务") {
		t.Fatalf("worker 应收到 task: %q", joined)
	}
	if !strings.Contains(joined, "worker-system") {
		t.Fatalf("worker 应使用自身 system prompt: %q", joined)
	}
}

func TestMaxConcurrentWorkersRespected(t *testing.T) {
	limits := NewLimits(0, 1)
	if err := limits.AcquireWorker(context.Background()); err != nil {
		t.Fatal(err)
	}
	if limits.ActiveWorkers() != 1 {
		t.Fatalf("active=%d", limits.ActiveWorkers())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	err := limits.AcquireWorker(ctx)
	if err == nil {
		t.Fatal("max=1 时应阻塞至 ctx 取消")
	}
	limits.ReleaseWorker()
	if limits.ActiveWorkers() != 0 {
		t.Fatalf("release 后 active=%d", limits.ActiveWorkers())
	}
	if err := limits.AcquireWorker(context.Background()); err != nil {
		t.Fatal(err)
	}
	limits.ReleaseWorker()
}

func TestTokenBudgetConcurrentSafe(t *testing.T) {
	b := &planner.TokenBudget{Limit: 100}
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b.Add(1)
		}()
	}
	wg.Wait()
	if b.Used() != 50 {
		t.Fatalf("used=%d", b.Used())
	}
	if b.Exceeded() {
		t.Fatal("50 <= 100 不应超限")
	}
	b.Add(60)
	if !b.Exceeded() {
		t.Fatal("应超限")
	}
}

func TestWorkerFailureStructuredObservation(t *testing.T) {
	args, _ := json.Marshal(map[string]string{"task": "boom"})
	client := &recordingLLM{steps: []llm.Response{
		{ToolCalls: []llm.ToolCall{{ID: "d1", Type: "function", Function: llm.FunctionCall{Name: "delegate_to_flaky", Arguments: string(args)}}}},
		// worker 轮：空 steps 会复用最后一步；改为在 worker 调用时返回后 supervisor 收尾
		{Content: "should-not-reach-if-worker-errors-first"},
		{Content: "supervisor 收到结构化失败"},
	}}
	// 用会在 worker 内部调用工具并失败的场景不好控；改为无效参数路径 + 超时路径。
	runner := newTestRunner(client, 2)
	em, events := collectEvents()

	// 1) invalid arguments -> structured observation, ReAct 继续
	badArgs, _ := json.Marshal(map[string]string{"task": "   "})
	client.steps = []llm.Response{
		{ToolCalls: []llm.ToolCall{{ID: "d1", Type: "function", Function: llm.FunctionCall{Name: "delegate_to_flaky", Arguments: string(badArgs)}}}},
		{Content: "已处理失败 observation"},
	}
	def := &Definition{
		Mode:          "supervisor",
		MaxIterations: 5,
		Workers: []WorkerDef{{
			Name: "flaky",
			Definition: &Definition{
				SystemPrompt:  "worker",
				MaxIterations: 2,
			},
		}},
	}
	res, err := runner.Run(context.Background(), "s-fail", "", def, nil, "委派", nil, em, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Answer != "已处理失败 observation" {
		t.Fatalf("supervisor 应继续并作答: %+v", res)
	}
	var sawObs bool
	for _, e := range *events {
		if e.Type != planner.EventToolResult {
			continue
		}
		var payload map[string]any
		if json.Unmarshal([]byte(e.Data), &payload) != nil {
			continue
		}
		result, _ := payload["result"].(string)
		var obs DelegateObservation
		if json.Unmarshal([]byte(result), &obs) != nil {
			continue
		}
		if obs.Status == "error" && obs.ErrorCode == "invalid_arguments" && obs.Worker == "flaky" {
			sawObs = true
		}
	}
	if !sawObs {
		t.Fatalf("未看到结构化失败 observation, events=%v", *events)
	}
}

func TestWorkerTimeoutStructuredObservation(t *testing.T) {
	args, _ := json.Marshal(map[string]string{"task": "慢任务"})
	blocking := &blockingLLM{unblock: make(chan struct{})}
	hub := planner.NewConfirmHub()
	exec := tool.NewExecutor(tool.LogAuditor{}, time.Second)
	cm := planner.NewContextManager(24000, 0.7, nil)
	loop := planner.NewReactLoop(blocking, exec, cm, hub)
	reg := tool.NewRegistry()
	runner := NewRunnerWith(reg, loop, RunnerOptions{
		DefaultModel:         "test",
		AgentTimeout:         40 * time.Millisecond,
		MultiAgentTimeout:    2 * time.Second,
		ConfirmTimeout:       time.Second,
		MaxConcurrentWorkers: 1,
	})

	// 直接测 runDelegatedWorker：父 ctx 很快取消
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	go func() {
		time.Sleep(5 * time.Millisecond)
		// 让 worker LLM 一直阻塞直到 ctx done
	}()

	out, err := runner.runDelegatedWorker(ctx, "s-to", "slow", &Definition{SystemPrompt: "w", MaxIterations: 2},
		args, NewLimits(0, 1), nil, nil)
	if err != nil {
		t.Fatalf("失败应编码为 observation, err=%v", err)
	}
	var obs DelegateObservation
	if json.Unmarshal([]byte(out), &obs) != nil {
		t.Fatalf("bad json: %s", out)
	}
	if obs.Status != "error" || obs.ErrorCode != "worker_timeout_or_cancelled" || obs.Worker != "slow" {
		t.Fatalf("unexpected obs: %+v", obs)
	}
	close(blocking.unblock)
}

// blockingLLM 阻塞直到 unblock 关闭或 ctx 取消（通过不读 ctx——由上层超时取消 Run）。
type blockingLLM struct {
	unblock chan struct{}
}

func (b *blockingLLM) Chat(ctx context.Context, _ llm.Request, _ func(llm.StreamChunk)) (*llm.Response, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-b.unblock:
		return &llm.Response{Content: "late"}, nil
	}
}

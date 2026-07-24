package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/agent-platform/agent-engine/internal/llm"
	"github.com/agent-platform/agent-engine/internal/tool"
	"github.com/agent-platform/agent-engine/internal/tool/builtin"
)

// 与 data/seed-stage7-supervisor.sql 对齐的演示定义（结构校验，不依赖 DB）。

func demoOpsAssistant() *Definition {
	return &Definition{
		Mode:          "supervisor",
		SystemPrompt:  "运维助手 Supervisor",
		MaxIterations: 8,
		Workers: []WorkerDef{
			{
				Name:        "log_analyst",
				Description: "分析日志与指标",
				Definition: &Definition{
					SystemPrompt:  "日志分析 Worker",
					ToolIDs:       []int64{1, 2},
					MaxIterations: 6,
					Mode:          "single",
				},
			},
			{
				Name:        "incident_suggester",
				Description: "处置建议",
				Definition: &Definition{
					SystemPrompt:  "处置建议 Worker",
					MaxIterations: 4,
					Mode:          "single",
				},
			},
		},
	}
}

func demoCompetitorResearch() *Definition {
	return &Definition{
		Mode:          "supervisor",
		SystemPrompt:  "竞品调研 Supervisor",
		MaxIterations: 8,
		Workers: []WorkerDef{
			{
				Name:        "fetcher",
				Description: "抓取公开资料",
				Definition: &Definition{
					SystemPrompt:  "抓取 Worker",
					ToolIDs:       []int64{2},
					MaxIterations: 5,
					// 故意误标 supervisor + 嵌套，运行时应被剥离
					Mode: "supervisor",
					Workers: []WorkerDef{{
						Name:       "nested",
						Definition: &Definition{SystemPrompt: "不应暴露"},
					}},
				},
			},
			{
				Name:        "writer",
				Description: "撰写对比",
				Definition: &Definition{
					SystemPrompt:  "撰写 Worker",
					MaxIterations: 4,
					Mode:          "single",
				},
			},
		},
	}
}

func TestDemoOpsAssistantInjectsDelegateTools(t *testing.T) {
	args, _ := json.Marshal(map[string]string{"task": "分析错误率上升"})
	client := &recordingLLM{steps: []llm.Response{
		{ToolCalls: []llm.ToolCall{{ID: "d1", Type: "function", Function: llm.FunctionCall{
			Name: "delegate_to_log_analyst", Arguments: string(args),
		}}}},
		{Content: "错误率上升与依赖延迟相关"},
		{Content: "汇总：建议限流并扩容"},
	}}
	reg := tool.NewRegistry()
	_ = reg.RegisterBuiltins(map[string]tool.Handler{
		"calculator":   builtin.Calculator,
		"http_request": func(context.Context, json.RawMessage) (string, error) { return `{"status":200}`, nil },
	}, []tool.Definition{tool.BuiltinDefinitions()[0], tool.BuiltinDefinitions()[1]})
	runner := newTestRunner(client, 2)
	// 覆盖 registry，使 Worker 能解析 tool_ids
	runner.registry = reg

	em, _ := collectEvents()
	res, err := runner.Run(context.Background(), "demo-ops", "", demoOpsAssistant(), nil, "排查故障", nil, em, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Answer == "" {
		t.Fatal("empty answer")
	}
	first := client.firstToolSet()
	if !containsName(first, "delegate_to_log_analyst") || !containsName(first, "delegate_to_incident_suggester") {
		t.Fatalf("ops supervisor tools=%v", first)
	}
}

func TestDemoCompetitorResearchNoNestedDelegate(t *testing.T) {
	args, _ := json.Marshal(map[string]string{"task": "抓取公开页"})
	client := &recordingLLM{steps: []llm.Response{
		{ToolCalls: []llm.ToolCall{{ID: "d1", Type: "function", Function: llm.FunctionCall{
			Name: "delegate_to_fetcher", Arguments: string(args),
		}}}},
		{Content: "已抓取摘要"},
		{Content: "对比报告草稿"},
	}}
	runner := newTestRunner(client, 2)
	em, _ := collectEvents()
	if _, err := runner.Run(context.Background(), "demo-research", "", demoCompetitorResearch(), nil, "做竞品对比", nil, em, nil); err != nil {
		t.Fatal(err)
	}
	sets := client.allToolSets()
	if len(sets) < 2 {
		t.Fatalf("need supervisor+worker LLM calls, got %d", len(sets))
	}
	if !containsName(sets[0], "delegate_to_fetcher") || !containsName(sets[0], "delegate_to_writer") {
		t.Fatalf("supervisor tools=%v", sets[0])
	}
	for _, name := range sets[1] {
		if strings.HasPrefix(name, "delegate_to_") {
			t.Fatalf("fetcher worker must not redelegate, tools=%v", sets[1])
		}
	}
}

func TestDemoSeedWorkersJSONShape(t *testing.T) {
	// 与 SQL 种子同构的 JSON，确保 Admin/Engine 能解析关键字段。
	raw := `[
	  {"agent_id":"10","agent_version":1,"name":"log_analyst","description":"x",
	   "definition":{"system_prompt":"s","model":"m","temperature":0.3,"tool_ids":[1,2],
	     "kb_ids":[],"mcp_servers":[],"mode":"single","max_iterations":6,"workers":[]}}
	]`
	var workers []map[string]any
	if err := json.Unmarshal([]byte(raw), &workers); err != nil {
		t.Fatal(err)
	}
	if len(workers) != 1 {
		t.Fatal(workers)
	}
	def, _ := workers[0]["definition"].(map[string]any)
	if def["mode"] != "single" {
		t.Fatalf("mode=%v", def["mode"])
	}
}

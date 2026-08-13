package planner

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/agent-platform/agent-engine/internal/lease"
	"github.com/agent-platform/agent-engine/internal/llm"
	"github.com/agent-platform/agent-engine/internal/runstore"
	"github.com/agent-platform/agent-engine/internal/tool"
)

func TestReactLoopStopsOnLeaseFencedAtPreTool(t *testing.T) {
	args, _ := json.Marshal(map[string]string{"expression": "1+1"})
	client := &scriptedLLM{steps: []llm.Response{
		{ToolCalls: []llm.ToolCall{{ID: "c1", Type: "function", Function: llm.FunctionCall{Name: "calculator", Arguments: string(args)}}}},
		{Content: "不应到达"},
	}}
	loop, _ := newTestLoop(client)

	var toolExecuted atomic.Bool
	dangerous := calcTool()
	orig := dangerous.Handler
	dangerous.Handler = func(ctx context.Context, args json.RawMessage) (string, error) {
		toolExecuted.Store(true)
		return orig(ctx, args)
	}

	sink := CheckpointSinkFunc(func(_ context.Context, kind string, _ []byte) error {
		if kind == runstore.CheckpointPreTool {
			return lease.ErrFenced
		}
		return nil
	})
	em, _ := collectEvents()

	_, err := loop.Run(context.Background(), Options{
		SessionID: "fence-pre-tool", Model: "test", MaxIterations: 5, Checkpoints: sink,
	}, []*tool.Tool{dangerous}, nil, "算 1+1", em)

	if !errors.Is(err, lease.ErrFenced) {
		t.Fatalf("want ErrFenced, got %v", err)
	}
	if toolExecuted.Load() {
		t.Fatal("lease Assert 失败后不得执行工具")
	}
}

func TestReactLoopStopsOnCheckpointStoreFailAtPreTool(t *testing.T) {
	args, _ := json.Marshal(map[string]string{"expression": "2+2"})
	client := &scriptedLLM{steps: []llm.Response{
		{ToolCalls: []llm.ToolCall{{ID: "c2", Type: "function", Function: llm.FunctionCall{Name: "calculator", Arguments: string(args)}}}},
		{Content: "不应到达"},
	}}
	loop, _ := newTestLoop(client)

	var toolExecuted atomic.Bool
	tt := calcTool()
	orig := tt.Handler
	tt.Handler = func(ctx context.Context, args json.RawMessage) (string, error) {
		toolExecuted.Store(true)
		return orig(ctx, args)
	}

	sink := CheckpointSinkFunc(func(_ context.Context, kind string, _ []byte) error {
		if kind == runstore.CheckpointPreTool {
			return errors.New("disk full")
		}
		return nil
	})
	em, _ := collectEvents()

	_, err := loop.Run(context.Background(), Options{
		SessionID: "store-fail-pre-tool", Model: "test", MaxIterations: 5, Checkpoints: sink,
	}, []*tool.Tool{tt}, nil, "算", em)
	if err == nil {
		t.Fatal("pre_tool 存储失败应中止")
	}
	if errors.Is(err, lease.ErrFenced) {
		t.Fatal("普通存储失败不应包装为 ErrFenced")
	}
	if toolExecuted.Load() {
		t.Fatal("pre_tool 失败后不得执行工具")
	}
}

func TestReactLoopContinuesOnPostToolStoreFail(t *testing.T) {
	args, _ := json.Marshal(map[string]string{"expression": "3+3"})
	client := &scriptedLLM{steps: []llm.Response{
		{ToolCalls: []llm.ToolCall{{ID: "c3", Type: "function", Function: llm.FunctionCall{Name: "calculator", Arguments: string(args)}}}},
		{Content: "答案 6"},
	}}
	loop, _ := newTestLoop(client)
	sink := CheckpointSinkFunc(func(_ context.Context, kind string, _ []byte) error {
		if kind == runstore.CheckpointPostTool {
			return errors.New("transient store blip")
		}
		return nil
	})
	em, _ := collectEvents()
	res, err := loop.Run(context.Background(), Options{
		SessionID: "post-tool-fail", Model: "test", MaxIterations: 5, Checkpoints: sink,
	}, []*tool.Tool{calcTool()}, nil, "算", em)
	if err != nil {
		t.Fatal(err)
	}
	if res.Answer != "答案 6" {
		t.Fatalf("post_tool 失败应继续: %+v", res)
	}
}

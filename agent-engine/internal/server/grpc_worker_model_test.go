package server

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/agent-platform/agent-engine/api/agentpb"
	agentrt "github.com/agent-platform/agent-engine/internal/agent"
	"github.com/agent-platform/agent-engine/internal/lease"
	"github.com/agent-platform/agent-engine/internal/llm"
	"github.com/agent-platform/agent-engine/internal/planner"
	"github.com/agent-platform/agent-engine/internal/recovery"
	"github.com/agent-platform/agent-engine/internal/runstatus"
	"github.com/agent-platform/agent-engine/internal/runstore"
	"github.com/agent-platform/agent-engine/internal/tool"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

func workerModelRuntime(store runstore.OwnedStore, defaultModel string, client llm.Client, leases lease.Manager) (*EngineServer, *agentrt.Runner) {
	hub := planner.NewConfirmHub()
	loop := planner.NewReactLoop(client, tool.NewExecutor(nil, time.Second), planner.NewContextManager(24000, .7, nil), hub)
	runner := agentrt.NewRunnerWith(tool.NewRegistry(), loop, agentrt.RunnerOptions{DefaultModel: defaultModel, AgentTimeout: time.Second})
	return NewEngineServerWith(EngineDeps{Runner: runner, Sessions: agentrt.NewSessionManager(), ConfirmHub: hub,
		Runs: store, Leases: leases}), runner
}

func TestChatWorkerDefaultModelIsIndependentOfRoot(t *testing.T) {
	for _, rootModel := range []string{"", "explicit-root-model"} {
		t.Run("root_model="+rootModel, func(t *testing.T) {
			store := runstore.NewMemoryStore()
			request := sampleRequest("worker-default-baseline", "worker-default-baseline", 0)
			request.Definition.Model = rootModel
			request.Definition.Mode = "supervisor"
			request.Definition.Workers = []*agentpb.WorkerRef{{Name: "worker", Definition: &agentpb.AgentDefinition{Mode: "single", MaxIterations: 3}}}
			client := &scriptedLLM{steps: []llm.Response{
				{ToolCalls: []llm.ToolCall{{ID: "delegate", Type: "function", Function: llm.FunctionCall{Name: "delegate_to_worker", Arguments: `{"task":"worker task"}`}}}},
				{Content: "worker answer"}, {Content: "root answer"},
			}}
			server, _ := workerModelRuntime(store, "deployment-model-A", client, lease.NewMemoryManager())
			stream := &blankModelStream{}
			if err := server.Chat(request, stream); err != nil {
				t.Fatal(err)
			}
			if !hasType(stream.events, agentpb.AgentEvent_DONE) {
				t.Fatalf("events=%v", summarizeTypes(stream.events))
			}
			wantRoot := rootModel
			if wantRoot == "" {
				wantRoot = "deployment-model-A"
			}
			var models []string
			for _, req := range client.requests {
				models = append(models, req.Model)
			}
			want := []string{wantRoot, "deployment-model-A", wantRoot}
			t.Logf("fresh default A root=%q actual LLM models=%q", rootModel, models)
			if !reflect.DeepEqual(models, want) {
				t.Fatalf("models=%q want=%q", models, want)
			}
		})
	}
}

func TestWorkerDefaultModelRemainsFrozenAcrossDeployment(t *testing.T) {
	for _, path := range []string{"request_retry", "background_recovery"} {
		for _, rootModel := range []string{"", "explicit-root-model"} {
			for _, workerModel := range []string{"", "explicit-worker-model"} {
				t.Run(path+"/root_model="+rootModel+"/worker_model="+workerModel, func(t *testing.T) {
					ctx := context.Background()
					store := &interruptedClaimStore{OwnedStore: runstore.NewMemoryStore()}
					request := sampleRequest("worker-default-audit", "worker-default-audit", 0)
					request.Definition.Model = rootModel
					request.Definition.Mode = "supervisor"
					request.Definition.Workers = []*agentpb.WorkerRef{{Name: "worker", Definition: &agentpb.AgentDefinition{
						Model: workerModel, Mode: "single", MaxIterations: 3,
					}}}
					originalRequest := proto.Clone(request)
					wantRoot, wantChild := rootModel, workerModel
					if wantRoot == "" {
						wantRoot = "deployment-model-A"
					}
					if wantChild == "" {
						wantChild = "deployment-model-A"
					}
					before := &scriptedLLM{steps: []llm.Response{{Content: "must not execute"}}}
					deploymentA, _ := workerModelRuntime(store, "deployment-model-A", before, lease.NewMemoryManager())
					firstStream := &blankModelStream{}
					if err := deploymentA.Chat(request, firstStream); err != nil {
						t.Fatal(err)
					}
					if before.calls != 0 || !hasType(firstStream.events, agentpb.AgentEvent_ERROR) {
						t.Fatalf("interruption failed: calls=%d events=%v", before.calls, summarizeTypes(firstStream.events))
					}
					run, err := store.GetByRequestID(ctx, request.RequestId)
					if err != nil {
						t.Fatal(err)
					}
					frozen, err := DefinitionFromSnapshot(run.DefinitionSnapshot)
					if err != nil {
						t.Fatal(err)
					}
					if frozen.Model != wantRoot || frozen.Workers[0].Definition.Model != wantChild {
						t.Fatalf("unexpected persisted definition: %+v", frozen)
					}
					client := &scriptedLLM{steps: []llm.Response{
						{ToolCalls: []llm.ToolCall{{ID: "delegate", Type: "function", Function: llm.FunctionCall{Name: "delegate_to_worker", Arguments: `{"task":"worker task"}`}}}},
						{Content: "worker answer"}, {Content: "root answer"},
					}}
					leases := lease.NewMemoryManager()
					deploymentB, runner := workerModelRuntime(store, "deployment-model-B", client, leases)
					if path == "request_retry" {
						stream := &blankModelStream{}
						if err := deploymentB.Chat(request, stream); err != nil {
							t.Fatal(err)
						}
						if !hasType(stream.events, agentpb.AgentEvent_DONE) {
							t.Fatalf("retry events=%v", summarizeTypes(stream.events))
						}
					} else {
						handle, err := leases.Acquire(ctx, run.ID, "deployment-B", time.Minute)
						if err != nil {
							t.Fatal(err)
						}
						defer leases.Release(ctx, handle)
						resumer := &recovery.Resumer{Runs: store, Leases: leases, Runner: runner, ParseDefinition: DefinitionFromSnapshot}
						if err := resumer.Resume(ctx, run, handle); err != nil {
							t.Fatal(err)
						}
					}
					latest, err := store.GetByID(ctx, run.ID)
					if err != nil || latest.Status != runstatus.Succeeded {
						t.Fatalf("run=%+v err=%v", latest, err)
					}
					var models []string
					for _, req := range client.requests {
						models = append(models, req.Model)
					}
					want := []string{wantRoot, wantChild, wantRoot}
					t.Logf("persisted root=%q child=%q, deployment default A→B, actual LLM models=%q", frozen.Model, frozen.Workers[0].Definition.Model, models)
					if !reflect.DeepEqual(models, want) {
						t.Fatalf("same persisted run changed a model across deployment: got=%q want=%q", models, want)
					}
					if !proto.Equal(request, originalRequest) {
						t.Fatal("snapshot resolution changed caller request")
					}
				})
			}
		}
	}
}

func TestChatWorkerModelSnapshotPreservesMissingAndNestedDefinitions(t *testing.T) {
	store := &interruptedClaimStore{OwnedStore: runstore.NewMemoryStore()}
	request := sampleRequest("worker-model-shape", "worker-model-shape", 0)
	request.Definition.Model = "explicit-root-model"
	request.Definition.Mode = "supervisor"
	request.Definition.Workers = []*agentpb.WorkerRef{
		nil,
		{Name: "missing-definition"},
		{Name: "empty-model", Definition: &agentpb.AgentDefinition{Workers: []*agentpb.WorkerRef{{Name: "ignored-nested", Definition: &agentpb.AgentDefinition{}}}}},
		{Name: "explicit-model", Definition: &agentpb.AgentDefinition{Model: "explicit-worker-model"}},
	}
	originalRequest := proto.Clone(request)
	client := &blankModelLLM{}
	server, _ := workerModelRuntime(store, "deployment-model-A", client, lease.NewMemoryManager())
	if err := server.Chat(request, &blankModelStream{}); err != nil {
		t.Fatal(err)
	}
	if len(client.requests) != 0 {
		t.Fatal("interrupted startup executed LLM")
	}
	run, err := store.GetByID(context.Background(), request.RunId)
	if err != nil {
		t.Fatal(err)
	}
	var frozen agentpb.AgentDefinition
	if err := protojson.Unmarshal(run.DefinitionSnapshot, &frozen); err != nil {
		t.Fatal(err)
	}
	if len(frozen.Workers) != 4 || frozen.Workers[0].Definition != nil || frozen.Workers[1].Definition != nil {
		t.Fatalf("missing definitions were allocated: %v", &frozen)
	}
	if frozen.Workers[2].Definition.Model != "deployment-model-A" || frozen.Workers[3].Definition.Model != "explicit-worker-model" {
		t.Fatalf("direct worker models not preserved: %v", &frozen)
	}
	if frozen.Workers[2].Definition.Workers[0].Definition.Model != "" {
		t.Fatal("snapshot resolution recursed into unsupported nested worker")
	}
	if !proto.Equal(request, originalRequest) || request.Definition.Workers[0] != nil || request.Definition.Workers[1].Definition != nil {
		t.Fatal("snapshot resolution changed caller request or nil fields")
	}
}

func TestLegacyWorkerBlankSnapshotKeepsCurrentDefault(t *testing.T) {
	for _, path := range []string{"request_retry", "background_recovery"} {
		t.Run(path, func(t *testing.T) {
			ctx := context.Background()
			store := runstore.NewMemoryStore()
			request := sampleRequest("legacy-worker-default", "legacy-worker-default", 0)
			request.Definition.Model = "persisted-root-model"
			request.Definition.Mode = "supervisor"
			request.Definition.Workers = []*agentpb.WorkerRef{{Name: "worker", Definition: &agentpb.AgentDefinition{Mode: "single", MaxIterations: 3}}}
			snapshot, err := protojson.Marshal(request.Definition)
			if err != nil {
				t.Fatal(err)
			}
			run, _, err := store.CreateOrGet(ctx, runstore.CreateParams{ID: request.RunId, RequestID: request.RequestId,
				SessionID: request.SessionId, AgentID: request.AgentId, DefinitionSnapshot: snapshot, UserMessage: request.UserMessage})
			if err != nil {
				t.Fatal(err)
			}
			client := &scriptedLLM{steps: []llm.Response{
				{ToolCalls: []llm.ToolCall{{ID: "delegate", Type: "function", Function: llm.FunctionCall{Name: "delegate_to_worker", Arguments: `{"task":"worker task"}`}}}},
				{Content: "worker answer"}, {Content: "root answer"},
			}}
			leases := lease.NewMemoryManager()
			server, runner := workerModelRuntime(store, "current-default-model", client, leases)
			if path == "request_retry" {
				stream := &blankModelStream{}
				if err := server.Chat(request, stream); err != nil {
					t.Fatal(err)
				}
				if !hasType(stream.events, agentpb.AgentEvent_DONE) {
					t.Fatalf("retry events=%v", summarizeTypes(stream.events))
				}
			} else {
				handle, err := leases.Acquire(ctx, run.ID, "current-deployment", time.Minute)
				if err != nil {
					t.Fatal(err)
				}
				defer leases.Release(ctx, handle)
				resumer := &recovery.Resumer{Runs: store, Leases: leases, Runner: runner, ParseDefinition: DefinitionFromSnapshot}
				if err := resumer.Resume(ctx, run, handle); err != nil {
					t.Fatal(err)
				}
			}
			var models []string
			for _, req := range client.requests {
				models = append(models, req.Model)
			}
			want := []string{"persisted-root-model", "current-default-model", "persisted-root-model"}
			if !reflect.DeepEqual(models, want) {
				t.Fatalf("legacy models=%q want=%q", models, want)
			}
			latest, err := store.GetByID(ctx, run.ID)
			if err != nil || !reflect.DeepEqual(latest.DefinitionSnapshot, snapshot) {
				t.Fatalf("legacy snapshot changed: run=%+v error=%v", latest, err)
			}
		})
	}
}

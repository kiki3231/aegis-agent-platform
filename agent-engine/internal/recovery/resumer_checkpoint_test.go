package recovery

import (
	"context"
	"errors"
	"testing"
	"time"

	agentrt "github.com/agent-platform/agent-engine/internal/agent"
	"github.com/agent-platform/agent-engine/internal/lease"
	"github.com/agent-platform/agent-engine/internal/llm"
	"github.com/agent-platform/agent-engine/internal/planner"
	"github.com/agent-platform/agent-engine/internal/runstore"
	"github.com/agent-platform/agent-engine/internal/tool"
)

type failedCheckpointStore struct {
	runstore.OwnedStore
	checkpoint *runstore.Checkpoint
	err        error
}

func (s *failedCheckpointStore) LatestCheckpoint(context.Context, string) (*runstore.Checkpoint, error) {
	return s.checkpoint, s.err
}

func TestResumerDoesNotRestartWhenCheckpointReadOrDecodeFails(t *testing.T) {
	for _, corrupt := range []bool{false, true} {
		t.Run(map[bool]string{false: "read failure", true: "corrupt payload"}[corrupt], func(t *testing.T) {
			ctx := context.Background()
			store := &failedCheckpointStore{OwnedStore: runstore.NewMemoryStore(), err: errors.New("checkpoint read unavailable")}
			if corrupt {
				store.err = nil
				store.checkpoint = &runstore.Checkpoint{Kind: runstore.CheckpointPreTool, Payload: []byte(`{broken`)}
			}
			run, _, err := store.CreateOrGet(ctx, runstore.CreateParams{ID: "resume-checkpoint", RequestID: "request", SessionID: "session", DefinitionSnapshot: []byte(`{}`)})
			if err != nil {
				t.Fatal(err)
			}
			script := &scriptedLLM{steps: []llm.Response{{Content: "must not run"}}}
			loop := planner.NewReactLoop(script, tool.NewExecutor(tool.LogAuditor{}, time.Second), planner.NewContextManager(24000, 0.7, nil), planner.NewConfirmHub())
			runner := agentrt.NewRunnerWith(tool.NewRegistry(), loop, agentrt.RunnerOptions{DefaultModel: "test", AgentTimeout: time.Second})
			leases := lease.NewMemoryManager()
			handle, err := leases.Acquire(ctx, run.ID, "recovery", time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			resumer := &Resumer{Runs: store, Leases: leases, Runner: runner, ParseDefinition: func([]byte) (*agentrt.Definition, error) {
				return &agentrt.Definition{Model: "test", MaxIterations: 2}, nil
			}}
			if err = resumer.Resume(ctx, run, handle); err == nil {
				t.Fatal("checkpoint failure accepted")
			}
			if script.calls != 0 {
				t.Fatalf("checkpoint failure restarted execution with %d LLM calls", script.calls)
			}
		})
	}
}

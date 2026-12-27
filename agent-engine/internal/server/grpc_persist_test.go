package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/agent-platform/agent-engine/api/agentpb"
	"github.com/agent-platform/agent-engine/internal/metrics"
	"github.com/agent-platform/agent-engine/internal/runstore"
)

// failAppendStore 包装 MemoryStore，强制 AppendEvent 失败（R0-1）。
type failAppendStore struct {
	runstore.OwnedStore
	failAfter int // 成功写入 N 次后开始失败；0=立即失败
	appends   int
}

func (f *failAppendStore) AppendEvent(ctx context.Context, e runstore.Event) error {
	f.appends++
	if f.appends > f.failAfter {
		return errors.New("injected append failure")
	}
	return f.OwnedStore.AppendEvent(ctx, e)
}

func (f *failAppendStore) AppendEventsBatch(ctx context.Context, events []runstore.Event) error {
	f.appends += len(events)
	if f.appends > f.failAfter {
		return errors.New("injected append failure")
	}
	return f.OwnedStore.AppendEventsBatch(ctx, events)
}

func TestChatEventPersistFailedDoesNotSendAndEndsWithERROR(t *testing.T) {
	mem := runstore.NewMemoryStore()
	failing := &failAppendStore{OwnedStore: mem, failAfter: 0}
	h := startChatHarnessWithStore(t, failing)

	before := testutil.ToFloat64(metrics.EventPersistFailed)
	stream, err := h.client.Chat(context.Background(), sampleRequest("req-persist-fail", "", 0))
	if err != nil {
		t.Fatal(err)
	}
	var events []*agentpb.AgentEvent
	var businessSent bool
	for {
		ev, err := stream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("recv: %v", err)
		}
		events = append(events, ev)
		if ev.GetType() != agentpb.AgentEvent_ERROR {
			businessSent = true
		}
	}
	if businessSent {
		t.Fatalf("业务事件不应 Send，got %d events", len(events))
	}
	if len(events) == 0 {
		t.Fatal("应收到终态 ERROR")
	}
	last := events[len(events)-1]
	if last.GetType() != agentpb.AgentEvent_ERROR {
		t.Fatalf("want ERROR, got %v", last.GetType())
	}
	var payload map[string]string
	if err := json.Unmarshal([]byte(last.GetData()), &payload); err != nil {
		t.Fatal(err)
	}
	if payload["code"] != "EVENT_PERSIST_FAILED" {
		t.Fatalf("code=%q want EVENT_PERSIST_FAILED data=%s", payload["code"], last.GetData())
	}
	after := testutil.ToFloat64(metrics.EventPersistFailed)
	if after < before+1 {
		t.Fatalf("counter should increase: before=%.0f after=%.0f", before, after)
	}
	list, err := mem.ListEventsAfter(context.Background(), last.GetRunId(), 0)
	if err != nil {
		// run 可能已创建；若 Get 失败则 runId 为空时跳过
		if last.GetRunId() != "" {
			t.Fatal(err)
		}
		return
	}
	if len(list) != 0 {
		t.Fatalf("persist failed path should leave zero events in store, got %d", len(list))
	}
}

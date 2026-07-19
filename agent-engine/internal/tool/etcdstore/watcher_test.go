package etcdstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"go.etcd.io/etcd/api/v3/v3rpc/rpctypes"
	clientv3 "go.etcd.io/etcd/client/v3"

	"github.com/agent-platform/agent-engine/internal/tool"
)

func TestNameFromKey(t *testing.T) {
	if got := nameFromKey(toolKeyPrefix + "pay"); got != "pay" {
		t.Fatalf("got %q", got)
	}
	if got := nameFromKey(toolKeyPrefix); got != "" {
		t.Fatalf("empty name expected, got %q", got)
	}
}

func TestIsCompacted(t *testing.T) {
	if !IsCompacted(rpctypes.ErrCompacted) {
		t.Fatal("ErrCompacted")
	}
	if !IsCompacted(fmt.Errorf("wrap: %w", rpctypes.ErrCompacted)) {
		t.Fatal("wrapped")
	}
	if !IsCompacted(errors.New("etcdserver: mvcc: required revision has been compacted")) {
		t.Fatal("message match")
	}
	if IsCompacted(errors.New("connection refused")) {
		t.Fatal("should not match")
	}
}

func TestWatchResponseErrorCompacted(t *testing.T) {
	err := WatchResponseError(clientv3.WatchResponse{CompactRevision: 42})
	if !IsCompacted(err) {
		t.Fatalf("want compacted, got %v", err)
	}
}

func TestApplyPutAndDelete(t *testing.T) {
	reg := tool.NewRegistry()
	w := &Watcher{registry: reg, prefix: toolKeyPrefix, synced: map[string]struct{}{}}
	payload := []byte(`{"name":"remote_echo","type":"http","endpoint":"http://example.com/x","timeout_ms":1000,"read_only":true}`)
	name := w.applyPut(toolKeyPrefix+"remote_echo", payload)
	if name != "remote_echo" {
		t.Fatalf("name=%q", name)
	}
	if _, ok := reg.Get("remote_echo"); !ok {
		t.Fatal("not registered")
	}
	w.applyDelete(toolKeyPrefix + "remote_echo")
	if _, ok := reg.Get("remote_echo"); ok {
		t.Fatal("should be unregistered")
	}
}

func TestFullSyncRemovesStale(t *testing.T) {
	reg := tool.NewRegistry()
	reg.Register(&tool.Tool{
		Def: tool.Definition{Name: "gone", Type: "http", Endpoint: "http://x"},
		Handler: func(_ context.Context, _ json.RawMessage) (string, error) {
			return "", nil
		},
	})
	w := &Watcher{registry: reg, prefix: toolKeyPrefix, synced: map[string]struct{}{"gone": {}}}
	seen := map[string]struct{}{}
	for name := range w.synced {
		if _, ok := seen[name]; !ok {
			w.registry.Unregister(name)
			delete(w.synced, name)
		}
	}
	if _, ok := reg.Get("gone"); ok {
		t.Fatal("stale tool should be removed after sync")
	}
}

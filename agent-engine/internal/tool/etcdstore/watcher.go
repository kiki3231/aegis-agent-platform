package etcdstore

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	clientv3 "go.etcd.io/etcd/client/v3"

	"github.com/agent-platform/agent-engine/internal/tool"
)

const toolKeyPrefix = "/agent-platform/tools/"

// Watcher 监听 etcd 工具注册，动态刷新引擎侧 Registry
type Watcher struct {
	client   *clientv3.Client
	registry *tool.Registry
	prefix   string
}

// NewWatcher 创建 etcd watcher。连接失败返回 error，调用方记录 tips 并降级为仅内置工具。
func NewWatcher(endpoints []string, registry *tool.Registry) (*Watcher, error) {
	cli, err := clientv3.New(clientv3.Config{
		Endpoints:   endpoints,
		DialTimeout: 5 * time.Second,
	})
	if err != nil {
		return nil, fmt.Errorf("etcd connect: %w", err)
	}
	return &Watcher{client: cli, registry: registry, prefix: toolKeyPrefix}, nil
}

// Start 全量加载 + watch 增量。ctx 取消时停止。
func (w *Watcher) Start(ctx context.Context) error {
	resp, err := w.client.Get(ctx, w.prefix, clientv3.WithPrefix())
	if err != nil {
		return err
	}
	for _, kv := range resp.Kvs {
		w.applyPut(string(kv.Key), kv.Value)
	}
	slog.Info("etcd_tools_loaded", "count", len(resp.Kvs))

	ch := w.client.Watch(ctx, w.prefix, clientv3.WithPrefix())
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case wr, ok := <-ch:
			if !ok {
				return nil
			}
			for _, ev := range wr.Events {
				key := string(ev.Kv.Key)
				switch ev.Type {
				case clientv3.EventTypePut:
					w.applyPut(key, ev.Kv.Value)
				case clientv3.EventTypeDelete:
					w.applyDelete(key)
				}
			}
		}
	}
}

func (w *Watcher) applyPut(key string, val []byte) {
	var def tool.Definition
	if err := json.Unmarshal(val, &def); err != nil {
		slog.Warn("etcd_tool_parse_failed", "key", key, "err", err)
		return
	}
	h := w.buildHandler(def)
	w.registry.Register(&tool.Tool{Def: def, Handler: h})
	slog.Info("tool_registered", "name", def.Name, "type", def.Type)
}

func (w *Watcher) applyDelete(key string) {
	name := nameFromKey(key)
	if name != "" {
		w.registry.Unregister(name)
		slog.Info("tool_unregistered", "name", name)
	}
}

func nameFromKey(key string) string {
	if len(key) <= len(toolKeyPrefix) {
		return ""
	}
	return key[len(toolKeyPrefix):]
}

func (w *Watcher) Close() error {
	return w.client.Close()
}

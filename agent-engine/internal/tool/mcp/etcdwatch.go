package mcp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	clientv3 "go.etcd.io/etcd/client/v3"

	"github.com/agent-platform/agent-engine/internal/tool/etcdstore"
)

const mcpServerKeyPrefix = "/agent-platform/mcp-servers/"

// CatalogWatcher 监听 etcd MCP Server 目录，驱动 Manager.ApplySpec（无需重启 Engine）。
type CatalogWatcher struct {
	client  *clientv3.Client
	manager *Manager
	prefix  string
	synced  map[string]struct{}
}

func NewCatalogWatcher(endpoints []string, manager *Manager) (*CatalogWatcher, error) {
	if manager == nil {
		return nil, fmt.Errorf("mcp manager 不能为空")
	}
	cli, err := clientv3.New(clientv3.Config{
		Endpoints:   endpoints,
		DialTimeout: 5 * time.Second,
	})
	if err != nil {
		return nil, fmt.Errorf("etcd connect: %w", err)
	}
	return &CatalogWatcher{
		client:  cli,
		manager: manager,
		prefix:  mcpServerKeyPrefix,
		synced:  make(map[string]struct{}),
	}, nil
}

// Start 全量同步 + watch；断线/compaction 后自动全量恢复。
func (w *CatalogWatcher) Start(ctx context.Context) error {
	backoff := time.Second
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		rev, err := w.fullSync(ctx)
		if err != nil {
			slog.Warn("mcp_etcd_full_sync_failed", "err", err, "backoff", backoff)
			if !sleepCtx(ctx, backoff) {
				return ctx.Err()
			}
			backoff = nextBackoff(backoff)
			continue
		}
		backoff = time.Second
		slog.Info("mcp_etcd_watch_start", "rev", rev+1)
		err = w.watchFrom(ctx, rev+1)
		if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		if etcdstore.IsCompacted(err) {
			slog.Warn("mcp_etcd_watch_compacted", "err", err, "action", "full_resync")
			continue
		}
		slog.Warn("mcp_etcd_watch_disconnected", "err", err, "action", "reconnect")
		if !sleepCtx(ctx, backoff) {
			return ctx.Err()
		}
		backoff = nextBackoff(backoff)
	}
}

func (w *CatalogWatcher) fullSync(ctx context.Context) (int64, error) {
	resp, err := w.client.Get(ctx, w.prefix, clientv3.WithPrefix())
	if err != nil {
		return 0, err
	}
	seen := make(map[string]struct{}, len(resp.Kvs))
	for _, kv := range resp.Kvs {
		name := w.applyPut(ctx, string(kv.Key), kv.Value)
		if name != "" {
			seen[name] = struct{}{}
		}
	}
	for name := range w.synced {
		if _, ok := seen[name]; !ok {
			_ = w.manager.Detach(name)
			delete(w.synced, name)
			slog.Info("mcp_detached", "server", name, "reason", "full_sync_missing")
		}
	}
	for name := range seen {
		w.synced[name] = struct{}{}
	}
	slog.Info("mcp_etcd_loaded", "count", len(resp.Kvs), "rev", resp.Header.Revision)
	return resp.Header.Revision, nil
}

func (w *CatalogWatcher) watchFrom(ctx context.Context, rev int64) error {
	ch := w.client.Watch(ctx, w.prefix, clientv3.WithPrefix(), clientv3.WithRev(rev))
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case wr, ok := <-ch:
			if !ok {
				return fmt.Errorf("mcp etcd watch channel closed")
			}
			if err := etcdstore.WatchResponseError(wr); err != nil {
				return err
			}
			for _, ev := range wr.Events {
				key := string(ev.Kv.Key)
				switch ev.Type {
				case clientv3.EventTypePut:
					if name := w.applyPut(ctx, key, ev.Kv.Value); name != "" {
						w.synced[name] = struct{}{}
					}
				case clientv3.EventTypeDelete:
					name := nameFromMCPKey(key)
					if name != "" {
						_ = w.manager.Detach(name)
						delete(w.synced, name)
						slog.Info("mcp_detached", "server", name, "reason", "etcd_delete")
					}
				}
			}
		}
	}
}

func (w *CatalogWatcher) applyPut(ctx context.Context, key string, val []byte) string {
	spec, err := ParseServerSpec(val)
	if err != nil {
		slog.Warn("mcp_etcd_parse_failed", "key", key, "err", err)
		return ""
	}
	if spec.Name == "" {
		spec.Name = nameFromMCPKey(key)
	}
	if err := w.manager.ApplySpec(ctx, spec); err != nil {
		slog.Warn("mcp_apply_spec_failed", "server", spec.Name, "err", err)
		// 仍记入 synced，避免全量同步时反复 Detach；失败状态由指标/日志可见
	}
	return spec.Name
}

func nameFromMCPKey(key string) string {
	if len(key) <= len(mcpServerKeyPrefix) {
		return ""
	}
	return key[len(mcpServerKeyPrefix):]
}

func (w *CatalogWatcher) Close() error {
	return w.client.Close()
}

func nextBackoff(d time.Duration) time.Duration {
	n := d * 2
	if n > 30*time.Second {
		return 30 * time.Second
	}
	return n
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

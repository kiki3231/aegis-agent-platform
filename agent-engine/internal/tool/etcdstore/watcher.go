package etcdstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"go.etcd.io/etcd/api/v3/v3rpc/rpctypes"
	clientv3 "go.etcd.io/etcd/client/v3"

	"github.com/agent-platform/agent-engine/internal/tool"
)

const toolKeyPrefix = "/agent-platform/tools/"

// Watcher 监听 etcd 工具注册，动态刷新引擎侧 Registry。
// 支持：从明确 revision 续 watch、断线重连、compaction 后全量同步。
type Watcher struct {
	client   *clientv3.Client
	registry *tool.Registry
	prefix   string
	// synced 记录当前由 etcd 同步进来的工具名（不含 builtin）
	synced map[string]struct{}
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
	return &Watcher{
		client:   cli,
		registry: registry,
		prefix:   toolKeyPrefix,
		synced:   make(map[string]struct{}),
	}, nil
}

// Start 全量加载 + watch 增量；ctx 取消时停止。断线或 compaction 后自动全量恢复。
func (w *Watcher) Start(ctx context.Context) error {
	backoff := time.Second
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		rev, err := w.fullSync(ctx)
		if err != nil {
			slog.Warn("etcd_full_sync_failed", "err", err, "backoff", backoff)
			if !sleepCtx(ctx, backoff) {
				return ctx.Err()
			}
			backoff = nextBackoff(backoff)
			continue
		}
		backoff = time.Second
		slog.Info("etcd_watch_start", "rev", rev+1)
		err = w.watchFrom(ctx, rev+1)
		if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		if IsCompacted(err) {
			slog.Warn("etcd_watch_compacted", "err", err, "action", "full_resync")
			continue
		}
		slog.Warn("etcd_watch_disconnected", "err", err, "action", "reconnect")
		if !sleepCtx(ctx, backoff) {
			return ctx.Err()
		}
		backoff = nextBackoff(backoff)
	}
}

// fullSync 拉取 prefix 下全量键并重建动态工具集，返回当前 revision。
func (w *Watcher) fullSync(ctx context.Context) (int64, error) {
	resp, err := w.client.Get(ctx, w.prefix, clientv3.WithPrefix())
	if err != nil {
		return 0, err
	}
	seen := make(map[string]struct{}, len(resp.Kvs))
	for _, kv := range resp.Kvs {
		name := w.applyPut(string(kv.Key), kv.Value)
		if name != "" {
			seen[name] = struct{}{}
		}
	}
	// 移除 etcd 中已消失、但本地仍标记为已同步的工具
	for name := range w.synced {
		if _, ok := seen[name]; !ok {
			w.registry.Unregister(name)
			delete(w.synced, name)
			slog.Info("tool_unregistered", "name", name, "reason", "full_sync_missing")
		}
	}
	for name := range seen {
		w.synced[name] = struct{}{}
	}
	slog.Info("etcd_tools_loaded", "count", len(resp.Kvs), "rev", resp.Header.Revision)
	return resp.Header.Revision, nil
}

func (w *Watcher) watchFrom(ctx context.Context, rev int64) error {
	opts := []clientv3.OpOption{
		clientv3.WithPrefix(),
		clientv3.WithRev(rev),
	}
	ch := w.client.Watch(ctx, w.prefix, opts...)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case wr, ok := <-ch:
			if !ok {
				return fmt.Errorf("etcd watch channel closed")
			}
			if err := WatchResponseError(wr); err != nil {
				return err
			}
			for _, ev := range wr.Events {
				key := string(ev.Kv.Key)
				switch ev.Type {
				case clientv3.EventTypePut:
					if name := w.applyPut(key, ev.Kv.Value); name != "" {
						w.synced[name] = struct{}{}
					}
				case clientv3.EventTypeDelete:
					name := w.applyDelete(key)
					if name != "" {
						delete(w.synced, name)
					}
				}
			}
		}
	}
}

func (w *Watcher) applyPut(key string, val []byte) string {
	var def tool.Definition
	if err := json.Unmarshal(val, &def); err != nil {
		slog.Warn("etcd_tool_parse_failed", "key", key, "err", err)
		return ""
	}
	if def.Name == "" {
		def.Name = nameFromKey(key)
	}
	h := w.buildHandler(def)
	w.registry.Register(&tool.Tool{Def: def, Handler: h})
	slog.Info("tool_registered", "name", def.Name, "type", def.Type)
	return def.Name
}

func (w *Watcher) applyDelete(key string) string {
	name := nameFromKey(key)
	if name != "" {
		w.registry.Unregister(name)
		slog.Info("tool_unregistered", "name", name)
	}
	return name
}

func nameFromKey(key string) string {
	if len(key) <= len(toolKeyPrefix) {
		return ""
	}
	return key[len(toolKeyPrefix):]
}

// WatchResponseError 将 watch 响应中的 compaction / 取消转为 error。
func WatchResponseError(wr clientv3.WatchResponse) error {
	if wr.CompactRevision != 0 {
		return fmt.Errorf("%w: compact_revision=%d", rpctypes.ErrCompacted, wr.CompactRevision)
	}
	if err := wr.Err(); err != nil {
		return err
	}
	return nil
}

// IsCompacted 判断是否因 revision 被压缩而需要全量同步。
func IsCompacted(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, rpctypes.ErrCompacted) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "compacted") || strings.Contains(msg, "required revision is a future")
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

func (w *Watcher) Close() error {
	return w.client.Close()
}

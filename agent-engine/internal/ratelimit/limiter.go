package ratelimit

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// ErrLimited 任一维度超限时返回；调用方应快速拒绝，不启动执行 goroutine。
var ErrLimited = errors.New("rate limited")

// ErrUnavailable Redis 等后端不可用；限流路径 fail-closed。
var ErrUnavailable = errors.New("rate limit backend unavailable")

// Dimension 限流维度。
type Dimension string

const (
	DimGlobal Dimension = "global"
	DimUser   Dimension = "user"
	DimAgent  Dimension = "agent"
	DimModel  Dimension = "model"
)

// Key 一次 Chat 的四级限流键。User 暂用 session_id（协议尚无独立 user_id）。
type Key struct {
	User  string
	Agent string
	Model string
}

// Limiter 限流接口。
type Limiter interface {
	Allow(ctx context.Context, key Key) error
}

// Config 各级每窗口允许次数；<=0 表示该维关闭。
type Config struct {
	Global int
	User   int
	Agent  int
	Model  int
	Window time.Duration
}

// DefaultConfig 保守默认：防过载，非压测目标。
func DefaultConfig() Config {
	return Config{
		Global: 100,
		User:   20,
		Agent:  40,
		Model:  30,
		Window: time.Minute,
	}
}

// MemoryLimiter 进程内固定窗口计数（单测 / 无 Redis 降级时仍 fail-closed 于本机配额）。
type MemoryLimiter struct {
	cfg Config
	mu  sync.Mutex
	win map[string]*window
	now func() time.Time
}

type window struct {
	start time.Time
	count int
}

func NewMemoryLimiter(cfg Config) *MemoryLimiter {
	if cfg.Window <= 0 {
		cfg.Window = time.Minute
	}
	return &MemoryLimiter{cfg: cfg, win: map[string]*window{}, now: time.Now}
}

func (m *MemoryLimiter) Allow(_ context.Context, key Key) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	checks := []struct {
		dim   Dimension
		id    string
		limit int
	}{
		{DimGlobal, "all", m.cfg.Global},
		{DimUser, key.User, m.cfg.User},
		{DimAgent, key.Agent, m.cfg.Agent},
		{DimModel, key.Model, m.cfg.Model},
	}
	for _, c := range checks {
		if c.limit <= 0 {
			continue
		}
		id := c.id
		if id == "" {
			id = "_"
		}
		k := fmt.Sprintf("%s:%s", c.dim, id)
		w := m.win[k]
		if w == nil || now.Sub(w.start) >= m.cfg.Window {
			w = &window{start: now}
			m.win[k] = w
		}
		if w.count >= c.limit {
			return fmt.Errorf("%w: %s", ErrLimited, c.dim)
		}
	}
	// 全部通过后再递增，避免部分维度空耗
	for _, c := range checks {
		if c.limit <= 0 {
			continue
		}
		id := c.id
		if id == "" {
			id = "_"
		}
		k := fmt.Sprintf("%s:%s", c.dim, id)
		m.win[k].count++
	}
	return nil
}

// NopLimiter 始终放行（仅当 RATE_LIMIT_ENABLED=false）。
type NopLimiter struct{}

func (NopLimiter) Allow(context.Context, Key) error { return nil }

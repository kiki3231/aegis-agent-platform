package planner

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/agent-platform/agent-engine/internal/llm"
)

// ResultStore 完整工具结果外置存储（Redis 实现 / 内存降级），
// 上下文压缩后 LLM 仍可通过引用 key 二次查询完整内容。
type ResultStore interface {
	Save(ctx context.Context, key, value string, ttl time.Duration) error
	Load(ctx context.Context, key string) (string, error)
}

// MemoryResultStore 无 Redis 时的进程内降级实现
type MemoryResultStore struct {
	mu sync.RWMutex
	m  map[string]string
}

func NewMemoryResultStore() *MemoryResultStore {
	return &MemoryResultStore{m: make(map[string]string)}
}

func (s *MemoryResultStore) Save(_ context.Context, key, value string, _ time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[key] = value
	return nil
}

func (s *MemoryResultStore) Load(_ context.Context, key string) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.m[key]
	if !ok {
		return "", fmt.Errorf("result %s not found", key)
	}
	return v, nil
}

// ContextManager 上下文窗口管理：token 预算估算 + 历史压缩。
//
// 压缩策略（见文档 5.1）：
//   - 估算总 token 超预算的 70% 时触发；
//   - 从最早的非 system 轮次开始压缩：工具结果替换为摘要 + 外置引用 key；
//   - 早期 assistant/user 轮次折叠为一条简短的历史概要消息；
//   - 最近 keepRecent 条消息永不压缩（保证当前推理连贯）。
type ContextManager struct {
	budget     int // token 预算
	rate       float64
	keepRecent int
	store      ResultStore
	resultTTL  time.Duration
}

func NewContextManager(budget int, rate float64, store ResultStore) *ContextManager {
	if budget <= 0 {
		budget = 24000
	}
	if rate <= 0 || rate > 1 {
		rate = 0.7
	}
	if store == nil {
		store = NewMemoryResultStore()
	}
	return &ContextManager{budget: budget, rate: rate, keepRecent: 6, store: store, resultTTL: 2 * time.Hour}
}

// EstimateTokens 粗略估算：中文约 2 字符/token 折中。
// 生产可换 tiktoken；这里避免引重依赖且误差在压缩场景可接受。
func EstimateTokens(msgs []llm.Message) int {
	total := 0
	for _, m := range msgs {
		total += utf8.RuneCountInString(m.Content)/2 + 8 // 8 为角色/结构开销
		for _, tc := range m.ToolCalls {
			total += (len(tc.Function.Name) + len(tc.Function.Arguments)) / 3
		}
	}
	return total
}

// Compact 若超预算则压缩历史，返回（可能被替换的）消息切片。
func (cm *ContextManager) Compact(ctx context.Context, sessionID string, msgs []llm.Message) []llm.Message {
	threshold := int(float64(cm.budget) * cm.rate)
	if EstimateTokens(msgs) <= threshold {
		return msgs
	}

	// 保护区间：system prompt（首条）+ 最近 keepRecent 条
	firstIdx := 0
	if len(msgs) > 0 && msgs[0].Role == "system" {
		firstIdx = 1
	}
	protectFrom := len(msgs) - cm.keepRecent
	for protectFrom > firstIdx && msgs[protectFrom].Role == "tool" {
		protectFrom--
	}
	if protectFrom <= firstIdx {
		return msgs // 太短，无可压缩
	}

	out := make([]llm.Message, 0, len(msgs))
	out = append(out, msgs[:firstIdx]...)

	var summary []string
	for i := firstIdx; i < protectFrom; i++ {
		m := msgs[i]
		switch m.Role {
		case "tool":
			// 完整结果外置，上下文只留摘要引用
			key := fmt.Sprintf("toolresult:%s:%d", sessionID, i)
			_ = cm.store.Save(ctx, key, m.Content, cm.resultTTL)
			summary = append(summary, fmt.Sprintf("[工具结果(已截断,完整结果引用=%s)]: %s", key, clip(m.Content, 120)))
		case "user":
			summary = append(summary, "[用户]: "+clip(m.Content, 100))
		case "assistant":
			for _, tc := range m.ToolCalls {
				summary = append(summary, fmt.Sprintf("[助手调用工具]: %s(%s)", tc.Function.Name, clip(tc.Function.Arguments, 80)))
			}
			if m.Content != "" {
				summary = append(summary, "[助手]: "+clip(m.Content, 100))
			}
		}
	}

	out = append(out, llm.Message{
		Role:    "user",
		Content: "（系统注入·历史压缩摘要，早期对话已折叠如下，如需完整工具结果可说明引用 key）\n" + strings.Join(summary, "\n"),
	})
	out = append(out, msgs[protectFrom:]...)
	return out
}

// clip 按 rune 截断，不分配完整 []rune；未超长时返回原字符串。
func clip(s string, n int) string {
	if n < 0 {
		n = 0
	}
	i := 0
	for count := 0; count < n && i < len(s); count++ {
		_, size := utf8.DecodeRuneInString(s[i:])
		i += size
	}
	if i >= len(s) {
		return s
	}
	return s[:i] + "..."
}

package llm

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"math/rand"
	"sync"
	"time"
)

// ResilienceConfig LLM 调用过载保护参数（骨架：退避 + 熔断 + 并发上限）。
type ResilienceConfig struct {
	MaxRetries         int
	BaseBackoff        time.Duration
	MaxBackoff         time.Duration
	FailureThreshold   int
	OpenTimeout        time.Duration
	HalfOpenMaxProbes  int
	MaxConcurrentCalls int
}

// DefaultResilienceConfig 保守默认值：少次重试、快速熔断，避免 429/5xx 重试风暴。
func DefaultResilienceConfig() ResilienceConfig {
	return ResilienceConfig{
		MaxRetries:         2,
		BaseBackoff:        200 * time.Millisecond,
		MaxBackoff:         2 * time.Second,
		FailureThreshold:   5,
		OpenTimeout:        30 * time.Second,
		HalfOpenMaxProbes:  1,
		MaxConcurrentCalls: 32,
	}
}

type circuitState int

const (
	circuitClosed circuitState = iota
	circuitOpen
	circuitHalfOpen
)

// CircuitBreaker 简易熔断器：连续失败达阈值后开路，超时后半开探测。
type CircuitBreaker struct {
	mu               sync.Mutex
	state            circuitState
	failures         int
	openedAt         time.Time
	halfOpenProbes   int
	failureThreshold int
	openTimeout      time.Duration
	halfOpenMax      int
	now              func() time.Time
}

func NewCircuitBreaker(failureThreshold int, openTimeout time.Duration, halfOpenMax int) *CircuitBreaker {
	if failureThreshold < 1 {
		failureThreshold = 1
	}
	if halfOpenMax < 1 {
		halfOpenMax = 1
	}
	return &CircuitBreaker{
		state:            circuitClosed,
		failureThreshold: failureThreshold,
		openTimeout:      openTimeout,
		halfOpenMax:      halfOpenMax,
		now:              time.Now,
	}
}

// ErrCircuitOpen 熔断开路时的快速失败（不发起上游调用）。
var ErrCircuitOpen = errors.New("llm circuit open")

func (cb *CircuitBreaker) Allow() error {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	switch cb.state {
	case circuitClosed:
		return nil
	case circuitOpen:
		if cb.now().Sub(cb.openedAt) >= cb.openTimeout {
			cb.state = circuitHalfOpen
			cb.halfOpenProbes = 0
		} else {
			return ErrCircuitOpen
		}
		fallthrough
	case circuitHalfOpen:
		if cb.halfOpenProbes >= cb.halfOpenMax {
			return ErrCircuitOpen
		}
		cb.halfOpenProbes++
		return nil
	default:
		return nil
	}
}

func (cb *CircuitBreaker) OnSuccess() {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	cb.failures = 0
	cb.halfOpenProbes = 0
	cb.state = circuitClosed
}

func (cb *CircuitBreaker) OnFailure() {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	if cb.state == circuitHalfOpen {
		cb.state = circuitOpen
		cb.openedAt = cb.now()
		cb.halfOpenProbes = 0
		cb.failures = cb.failureThreshold
		return
	}
	cb.failures++
	if cb.failures >= cb.failureThreshold {
		cb.state = circuitOpen
		cb.openedAt = cb.now()
	}
}

func (cb *CircuitBreaker) State() string {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	switch cb.state {
	case circuitOpen:
		return "open"
	case circuitHalfOpen:
		return "half-open"
	default:
		return "closed"
	}
}

// ResilientClient 装饰底层 Client：有界并发、熔断、仅对可重试错误退避。
// 流式请求（onChunk != nil）不重试，避免重复消费部分响应。
type ResilientClient struct {
	inner   Client
	cfg     ResilienceConfig
	breaker *CircuitBreaker
	sem     chan struct{}
	sleep   func(context.Context, time.Duration) error
	randMu  sync.Mutex
	rand    *rand.Rand
}

// WithResilience 包装 Client。cfg 零值字段由 DefaultResilienceConfig 补齐。
func WithResilience(inner Client, cfg ResilienceConfig) Client {
	def := DefaultResilienceConfig()
	if cfg.MaxRetries <= 0 {
		cfg.MaxRetries = def.MaxRetries
	}
	if cfg.BaseBackoff <= 0 {
		cfg.BaseBackoff = def.BaseBackoff
	}
	if cfg.MaxBackoff <= 0 {
		cfg.MaxBackoff = def.MaxBackoff
	}
	if cfg.FailureThreshold <= 0 {
		cfg.FailureThreshold = def.FailureThreshold
	}
	if cfg.OpenTimeout <= 0 {
		cfg.OpenTimeout = def.OpenTimeout
	}
	if cfg.HalfOpenMaxProbes <= 0 {
		cfg.HalfOpenMaxProbes = def.HalfOpenMaxProbes
	}
	if cfg.MaxConcurrentCalls <= 0 {
		cfg.MaxConcurrentCalls = def.MaxConcurrentCalls
	}
	return &ResilientClient{
		inner:   inner,
		cfg:     cfg,
		breaker: NewCircuitBreaker(cfg.FailureThreshold, cfg.OpenTimeout, cfg.HalfOpenMaxProbes),
		sem:     make(chan struct{}, cfg.MaxConcurrentCalls),
		sleep: func(ctx context.Context, d time.Duration) error {
			t := time.NewTimer(d)
			defer t.Stop()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-t.C:
				return nil
			}
		},
		rand: rand.New(rand.NewSource(time.Now().UnixNano())),
	}
}

func (c *ResilientClient) Chat(ctx context.Context, req Request, onChunk func(StreamChunk)) (*Response, error) {
	select {
	case c.sem <- struct{}{}:
		defer func() { <-c.sem }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	attempts := c.cfg.MaxRetries + 1

	var lastErr error
	for i := 0; i < attempts; i++ {
		if err := c.breaker.Allow(); err != nil {
			return nil, err
		}
		emittedChunk := false
		var wrappedOnChunk func(StreamChunk)
		if onChunk != nil {
			wrappedOnChunk = func(ch StreamChunk) {
				emittedChunk = true
				onChunk(ch)
			}
		}
		resp, err := c.inner.Chat(ctx, req, wrappedOnChunk)
		if err == nil {
			c.breaker.OnSuccess()
			return resp, nil
		}
		lastErr = err
		retryable := IsRetryable(err)
		if retryable || errors.Is(err, context.DeadlineExceeded) {
			c.breaker.OnFailure()
		} else {
			// 业务 4xx 等不计入熔断，避免用错误密钥打爆熔断
			c.breaker.OnSuccess()
		}
		// 已吐出首个 chunk 的流式响应禁止重试，避免客户端收到重复内容；首包前的 429/5xx 可安全退避重试
		if emittedChunk || !retryable || i == attempts-1 {
			break
		}
		backoff := c.backoff(i)
		slog.Warn("llm_retry",
			"attempt", i+1,
			"max_attempts", attempts,
			"backoff", backoff.String(),
			"err", err.Error(),
			"circuit", c.breaker.State(),
		)
		if err := c.sleep(ctx, backoff); err != nil {
			return nil, err
		}
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("llm call failed")
	}
	return nil, lastErr
}

func (c *ResilientClient) backoff(attempt int) time.Duration {
	// 指数退避 + 全抖动，上限 MaxBackoff
	exp := math.Pow(2, float64(attempt))
	base := float64(c.cfg.BaseBackoff) * exp
	if base > float64(c.cfg.MaxBackoff) {
		base = float64(c.cfg.MaxBackoff)
	}
	c.randMu.Lock()
	jitter := c.rand.Float64() * base
	c.randMu.Unlock()
	return time.Duration(jitter)
}

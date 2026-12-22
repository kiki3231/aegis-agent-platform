package llm

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

type stubClient struct {
	calls atomic.Int32
	fn    func(ctx context.Context, n int) (*Response, error)
}

func (s *stubClient) Chat(ctx context.Context, req Request, onChunk func(StreamChunk)) (*Response, error) {
	n := int(s.calls.Add(1))
	return s.fn(ctx, n)
}

func TestIsRetryable(t *testing.T) {
	if !IsRetryable(&HTTPStatusError{StatusCode: 429}) {
		t.Fatal("429 should retry")
	}
	if !IsRetryable(&HTTPStatusError{StatusCode: 503}) {
		t.Fatal("503 should retry")
	}
	if IsRetryable(&HTTPStatusError{StatusCode: 400}) {
		t.Fatal("400 must not retry")
	}
	if IsRetryable(&HTTPStatusError{StatusCode: 401}) {
		t.Fatal("401 must not retry")
	}
	if IsRetryable(errors.New("network boom")) {
		t.Fatal("unknown errors must not retry (avoid storms)")
	}
}

func TestResilientRetries429ThenSucceeds(t *testing.T) {
	stub := &stubClient{fn: func(ctx context.Context, n int) (*Response, error) {
		if n < 3 {
			return nil, &HTTPStatusError{StatusCode: 429, Body: "rate limit"}
		}
		return &Response{Content: "ok"}, nil
	}}
	client := WithResilience(stub, ResilienceConfig{
		MaxRetries:         3,
		BaseBackoff:        time.Millisecond,
		MaxBackoff:         5 * time.Millisecond,
		FailureThreshold:   100,
		OpenTimeout:        time.Minute,
		MaxConcurrentCalls: 4,
	}).(*ResilientClient)
	client.sleep = func(ctx context.Context, d time.Duration) error { return nil }

	resp, err := client.Chat(context.Background(), Request{Model: "m"}, nil)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if resp.Content != "ok" {
		t.Fatalf("content=%q", resp.Content)
	}
	if stub.calls.Load() != 3 {
		t.Fatalf("calls=%d want 3", stub.calls.Load())
	}
}

func TestResilientNoRetryOn400(t *testing.T) {
	stub := &stubClient{fn: func(ctx context.Context, n int) (*Response, error) {
		return nil, &HTTPStatusError{StatusCode: 400, Body: "bad"}
	}}
	client := WithResilience(stub, ResilienceConfig{
		MaxRetries:         5,
		BaseBackoff:        time.Millisecond,
		FailureThreshold:   100,
		MaxConcurrentCalls: 4,
	}).(*ResilientClient)
	client.sleep = func(ctx context.Context, d time.Duration) error { return nil }

	_, err := client.Chat(context.Background(), Request{}, nil)
	if err == nil {
		t.Fatal("expected error")
	}
	if stub.calls.Load() != 1 {
		t.Fatalf("calls=%d want 1 (no retry storm)", stub.calls.Load())
	}
}

func TestResilientRetriesStreamingBeforeFirstChunk(t *testing.T) {
	stub := &stubClient{fn: func(ctx context.Context, n int) (*Response, error) {
		if n < 3 {
			return nil, &HTTPStatusError{StatusCode: 503, Body: "unavailable"}
		}
		return &Response{Content: "ok"}, nil
	}}
	client := WithResilience(stub, ResilienceConfig{
		MaxRetries:         3,
		BaseBackoff:        time.Millisecond,
		FailureThreshold:   100,
		MaxConcurrentCalls: 4,
	}).(*ResilientClient)
	client.sleep = func(ctx context.Context, d time.Duration) error { return nil }

	resp, err := client.Chat(context.Background(), Request{}, func(StreamChunk) {})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if resp.Content != "ok" || stub.calls.Load() != 3 {
		t.Fatalf("want retry to succeed on attempt 3; got content=%q calls=%d", resp.Content, stub.calls.Load())
	}
}

func TestResilientNoRetryStreamingAfterChunk(t *testing.T) {
	var calls atomic.Int32
	client := WithResilience(&chunkThenErrClient{calls: &calls}, ResilienceConfig{
		MaxRetries:         5,
		BaseBackoff:        time.Millisecond,
		FailureThreshold:   100,
		MaxConcurrentCalls: 4,
	}).(*ResilientClient)
	client.sleep = func(ctx context.Context, d time.Duration) error { return nil }

	_, err := client.Chat(context.Background(), Request{}, func(StreamChunk) {})
	if err == nil {
		t.Fatal("expected error")
	}
	if calls.Load() != 1 {
		t.Fatalf("stream after emitting chunk must not retry; calls=%d", calls.Load())
	}
}

type chunkThenErrClient struct {
	calls *atomic.Int32
}

func (c *chunkThenErrClient) Chat(_ context.Context, _ Request, onChunk func(StreamChunk)) (*Response, error) {
	c.calls.Add(1)
	if onChunk != nil {
		onChunk(StreamChunk{ContentDelta: "partial"})
	}
	return nil, &HTTPStatusError{StatusCode: 503, Body: "mid-stream fail"}
}

func TestCircuitOpensAndFailFast(t *testing.T) {
	stub := &stubClient{fn: func(ctx context.Context, n int) (*Response, error) {
		return nil, &HTTPStatusError{StatusCode: 503, Body: "down"}
	}}
	client := WithResilience(stub, ResilienceConfig{
		MaxRetries:         0,
		FailureThreshold:   2,
		OpenTimeout:        time.Hour,
		MaxConcurrentCalls: 4,
	}).(*ResilientClient)
	client.sleep = func(ctx context.Context, d time.Duration) error { return nil }

	for i := 0; i < 2; i++ {
		_, _ = client.Chat(context.Background(), Request{}, nil)
	}
	before := stub.calls.Load()
	_, err := client.Chat(context.Background(), Request{}, nil)
	if !errors.Is(err, ErrCircuitOpen) {
		t.Fatalf("want ErrCircuitOpen, got %v", err)
	}
	if stub.calls.Load() != before {
		t.Fatalf("open circuit must not call upstream; calls %d -> %d", before, stub.calls.Load())
	}
}

func TestCircuitBreakerHalfOpenProbe(t *testing.T) {
	cb := NewCircuitBreaker(1, 10*time.Millisecond, 1)
	fixed := time.Unix(0, 0)
	cb.now = func() time.Time { return fixed }

	_ = cb.Allow()
	cb.OnFailure()
	if err := cb.Allow(); !errors.Is(err, ErrCircuitOpen) {
		t.Fatalf("expected open, got %v", err)
	}
	fixed = fixed.Add(20 * time.Millisecond)
	if err := cb.Allow(); err != nil {
		t.Fatalf("half-open allow: %v", err)
	}
	cb.OnSuccess()
	if cb.State() != "closed" {
		t.Fatalf("state=%s", cb.State())
	}
}

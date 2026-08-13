// Command loadtest：压测脚手架（gRPC Chat 或经 Admin HTTP+SSE）。
// gRPC 模式直打引擎，绕过 Java 入口；HTTP 模式经 Admin :8080，可观测 OVERLOADED。
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/agent-platform/agent-engine/api/agentpb"
	"github.com/google/uuid"
)

func main() {
	mode := flag.String("mode", "grpc", "transport: grpc (engine direct) | http (Admin SSE)")
	addr := flag.String("addr", "127.0.0.1:50051", "Engine gRPC address (mode=grpc)")
	httpURL := flag.String("http-url", "http://127.0.0.1:8080/api/v1/chat", "Admin Chat SSE URL (mode=http)")
	tokenURL := flag.String("token-url", "http://127.0.0.1:8080/api/v1/auth/token", "dev login URL for JWT (mode=http)")
	username := flag.String("username", "developer", "dev user for token (mode=http)")
	password := flag.String("password", "developer", "dev password for token (mode=http)")
	token := flag.String("token", "", "Bearer JWT; if empty and mode=http, fetch via -token-url")
	agentID := flag.Int64("agent-id", 1, "Admin agent id (mode=http; must exist & published)")
	concurrency := flag.Int("concurrency", 50, "concurrency for single-level run")
	requests := flag.Int("requests", 200, "total requests per level")
	ladder := flag.String("ladder", "", "comma-separated concurrency levels (e.g. 32,64,96,128); overrides -concurrency")
	timeout := flag.Duration("timeout", 60*time.Second, "per-request timeout")
	outPath := flag.String("out", "", "optional JSON summary output path")
	flag.Parse()

	levels := []int{*concurrency}
	if strings.TrimSpace(*ladder) != "" {
		levels = nil
		for _, part := range strings.Split(*ladder, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			n, err := strconv.Atoi(part)
			if err != nil || n < 1 {
				fmt.Fprintf(os.Stderr, "invalid ladder value: %q\n", part)
				os.Exit(2)
			}
			levels = append(levels, n)
		}
		if len(levels) == 0 {
			fmt.Fprintln(os.Stderr, "empty -ladder")
			os.Exit(2)
		}
	}

	var runner levelRunner
	note := ""
	switch strings.ToLower(strings.TrimSpace(*mode)) {
	case "grpc":
		conn, err := grpc.NewClient(*addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
		if err != nil {
			fmt.Fprintf(os.Stderr, "dial %s: %v\n", *addr, err)
			os.Exit(1)
		}
		defer conn.Close()
		client := agentpb.NewAgentEngineClient(conn)
		runner = func(c, total int, to time.Duration) levelSummary {
			return runLevelGRPC(client, c, total, to)
		}
		note = "gRPC direct to engine — bypasses Java Admin SSE thread pool; not the real entry capacity."
	case "http":
		bearer := strings.TrimSpace(*token)
		if bearer == "" {
			var err error
			bearer, err = fetchToken(*tokenURL, *username, *password)
			if err != nil {
				fmt.Fprintf(os.Stderr, "fetch token: %v\n", err)
				os.Exit(1)
			}
		}
		hc := &http.Client{Timeout: 0} // per-request context governs timeout
		runner = func(c, total int, to time.Duration) levelSummary {
			return runLevelHTTP(hc, *httpURL, bearer, *agentID, c, total, to)
		}
		note = "HTTP+SSE via Admin :8080 — real entry; expect OVERLOADED near executor max+queue (~96 default)."
	default:
		fmt.Fprintf(os.Stderr, "unknown -mode %q (want grpc|http)\n", *mode)
		os.Exit(2)
	}

	summaries := make([]levelSummary, 0, len(levels))
	firstOverloaded := 0
	for _, c := range levels {
		fmt.Printf("== mode=%s concurrency=%d requests=%d ==\n", *mode, c, *requests)
		sum := runner(c, *requests, *timeout)
		printSummary(sum)
		summaries = append(summaries, sum)
		if firstOverloaded == 0 && sum.Overloaded > 0 {
			firstOverloaded = c
			fmt.Printf("first_overloaded_at_concurrency=%d overloaded=%d\n", c, sum.Overloaded)
		}
	}

	if *outPath != "" {
		b, _ := json.MarshalIndent(map[string]any{
			"mode":                         *mode,
			"addr":                         *addr,
			"http_url":                     *httpURL,
			"levels":                       summaries,
			"first_overloaded_concurrency": firstOverloaded,
			"note":                         note,
			"created":                      time.Now().UTC().Format(time.RFC3339),
		}, "", "  ")
		if err := os.WriteFile(*outPath, b, 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "write out: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("wrote %s\n", *outPath)
	}
}

type levelRunner func(concurrency, total int, timeout time.Duration) levelSummary

type levelSummary struct {
	Concurrency int     `json:"concurrency"`
	Requests    int     `json:"requests"`
	OK          int64   `json:"ok"`
	Fail        int64   `json:"fail"`
	Overloaded  int64   `json:"overloaded"`
	RateLimited int64   `json:"rate_limited"`
	ErrorRate   float64 `json:"error_rate"`
	P50Ms       float64 `json:"p50_ms"`
	P95Ms       float64 `json:"p95_ms"`
	SampleError string  `json:"sample_error,omitempty"`
}

func runLevelGRPC(client agentpb.AgentEngineClient, concurrency, total int, timeout time.Duration) levelSummary {
	var ok, fail, overloaded atomic.Int64
	lat := make([]time.Duration, 0, total)
	var latMu sync.Mutex

	jobs := make(chan int, total)
	for i := 0; i < total; i++ {
		jobs <- i
	}
	close(jobs)

	var wg sync.WaitGroup
	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range jobs {
				start := time.Now()
				err := oneChatGRPC(client, timeout)
				elapsed := time.Since(start)
				latMu.Lock()
				lat = append(lat, elapsed)
				latMu.Unlock()
				if err != nil {
					fail.Add(1)
					continue
				}
				ok.Add(1)
			}
		}()
	}
	wg.Wait()
	return summarize(concurrency, total, ok.Load(), fail.Load(), overloaded.Load(), lat)
}

func runLevelHTTP(hc *http.Client, url, bearer string, agentID int64, concurrency, total int, timeout time.Duration) levelSummary {
	var ok, fail, overloaded, rateLimited atomic.Int64
	lat := make([]time.Duration, 0, total)
	var latMu sync.Mutex
	var firstErr atomic.Value

	jobs := make(chan int, total)
	for i := 0; i < total; i++ {
		jobs <- i
	}
	close(jobs)

	var wg sync.WaitGroup
	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range jobs {
				start := time.Now()
				err := oneChatHTTP(hc, url, bearer, agentID, timeout)
				elapsed := time.Since(start)
				latMu.Lock()
				lat = append(lat, elapsed)
				latMu.Unlock()
				if err != nil {
					firstErr.CompareAndSwap(nil, err.Error())
					switch {
					case isOverloaded(err):
						overloaded.Add(1)
					case isRateLimited(err):
						rateLimited.Add(1)
					}
					fail.Add(1)
					continue
				}
				ok.Add(1)
			}
		}()
	}
	wg.Wait()
	sum := summarize(concurrency, total, ok.Load(), fail.Load(), overloaded.Load(), lat)
	sum.RateLimited = rateLimited.Load()
	if v := firstErr.Load(); v != nil {
		sum.SampleError = v.(string)
	}
	return sum
}

func summarize(concurrency, total int, ok, fail, overloaded int64, lat []time.Duration) levelSummary {
	sort.Slice(lat, func(i, j int) bool { return lat[i] < lat[j] })
	sum := levelSummary{
		Concurrency: concurrency,
		Requests:    total,
		OK:          ok,
		Fail:        fail,
		Overloaded:  overloaded,
	}
	if total > 0 {
		sum.ErrorRate = float64(sum.Fail) / float64(total)
	}
	sum.P50Ms = percentileMs(lat, 0.50)
	sum.P95Ms = percentileMs(lat, 0.95)
	return sum
}

func oneChatGRPC(client agentpb.AgentEngineClient, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req := &agentpb.AgentRequest{
		SessionId:    "loadtest-" + uuid.NewString()[:8],
		AgentId:      "loadtest",
		AgentVersion: 1,
		UserMessage:  "loadtest ping",
		RequestId:    uuid.NewString(),
		Definition: &agentpb.AgentDefinition{
			SystemPrompt:  "loadtest",
			Model:         "mock",
			Temperature:   0,
			Mode:          "single",
			MaxIterations: 2,
		},
	}
	stream, err := client.Chat(ctx, req)
	if err != nil {
		return err
	}
	var sawDoneOrErr bool
	for {
		ev, err := stream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		switch ev.GetType() {
		case agentpb.AgentEvent_DONE:
			sawDoneOrErr = true
		case agentpb.AgentEvent_ERROR:
			sawDoneOrErr = true
			return fmt.Errorf("engine error event: %s", ev.GetData())
		}
	}
	if !sawDoneOrErr {
		return fmt.Errorf("stream ended without DONE")
	}
	return nil
}

func oneChatHTTP(hc *http.Client, url, bearer string, agentID int64, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	body, _ := json.Marshal(map[string]any{
		"agentId":   agentID,
		"sessionId": "loadtest-" + uuid.NewString()[:8],
		"message":   "loadtest ping",
		"requestId": uuid.NewString(),
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable {
		return fmt.Errorf("OVERLOADED: http %d", resp.StatusCode)
	}
	if resp.StatusCode >= 400 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("http %d: %s", resp.StatusCode, string(b))
	}

	sc := bufio.NewScanner(resp.Body)
	// SSE lines can be longer than default 64K when events carry tool payloads
	buf := make([]byte, 0, 64*1024)
	sc.Buffer(buf, 1024*1024)
	eventName := "message"
	var sawDone bool
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "event:") {
			eventName = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			continue
		}
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		switch eventName {
		case "done":
			sawDone = true
		case "error":
			if strings.Contains(data, "OVERLOADED") {
				return fmt.Errorf("OVERLOADED: %s", data)
			}
			if strings.Contains(data, "RATE_LIMIT") {
				return fmt.Errorf("RATE_LIMITED: %s", data)
			}
			return fmt.Errorf("sse error: %s", data)
		}
		eventName = "message"
	}
	// SseEmitter 关流时常出现 unexpected EOF；已收到 done 视为成功
	if sawDone {
		return nil
	}
	if err := sc.Err(); err != nil {
		return err
	}
	return fmt.Errorf("sse ended without done")
}

func fetchToken(tokenURL, username, password string) (string, error) {
	body, _ := json.Marshal(map[string]string{"username": username, "password": password})
	resp, err := http.Post(tokenURL, "application/json", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return "", err
	}
	trim := bytes.TrimSpace(raw)
	if len(trim) > 0 && trim[0] == '<' {
		return "", fmt.Errorf("%s returned HTML (not Admin JWT JSON). Is agent-admin listening? Port may be occupied by another app — try -token-url/-http-url with the real Admin base (e.g. http://127.0.0.1:8081)", tokenURL)
	}
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("token http %d: %s", resp.StatusCode, string(trim))
	}
	var out struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("decode token JSON: %w; body=%q", err, string(trim[:min(120, len(trim))]))
	}
	if out.AccessToken == "" {
		return "", fmt.Errorf("empty access_token")
	}
	return out.AccessToken, nil
}

func isOverloaded(err error) bool {
	return err != nil && strings.Contains(err.Error(), "OVERLOADED")
}

func isRateLimited(err error) bool {
	return err != nil && strings.Contains(err.Error(), "RATE_LIMIT")
}

func percentileMs(sorted []time.Duration, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(float64(len(sorted)-1) * p)
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return float64(sorted[idx].Microseconds()) / 1000.0
}

func printSummary(s levelSummary) {
	fmt.Printf("ok=%d fail=%d overloaded=%d rate_limited=%d error_rate=%.4f p50_ms=%.1f p95_ms=%.1f\n",
		s.OK, s.Fail, s.Overloaded, s.RateLimited, s.ErrorRate, s.P50Ms, s.P95Ms)
	if s.SampleError != "" {
		fmt.Printf("sample_error=%s\n", s.SampleError)
	}
	if s.Requests > 0 && s.Concurrency >= 500 {
		fmt.Println("note: gRPC 500-level numbers bypass Java entry; annotate as engine-side short run.")
	}
}

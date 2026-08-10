// Command loadtest：阶段 8 压测脚手架（gRPC Chat 并发阶梯）。
// 默认从 50 并发起步；未实测档位不得对外宣称。
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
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
	addr := flag.String("addr", "127.0.0.1:50051", "Engine gRPC address")
	concurrency := flag.Int("concurrency", 50, "concurrency for single-level run")
	requests := flag.Int("requests", 200, "total requests per level")
	ladder := flag.String("ladder", "", "comma-separated concurrency levels (e.g. 50,100); overrides -concurrency")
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

	conn, err := grpc.NewClient(*addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		fmt.Fprintf(os.Stderr, "dial %s: %v\n", *addr, err)
		os.Exit(1)
	}
	defer conn.Close()
	client := agentpb.NewAgentEngineClient(conn)

	summaries := make([]levelSummary, 0, len(levels))
	for _, c := range levels {
		fmt.Printf("== level concurrency=%d requests=%d ==\n", c, *requests)
		sum := runLevel(client, c, *requests, *timeout)
		printSummary(sum)
		summaries = append(summaries, sum)
	}

	if *outPath != "" {
		b, _ := json.MarshalIndent(map[string]any{
			"addr":    *addr,
			"levels":  summaries,
			"note":    "Scaffold only. Do not claim unmeasured 500 concurrency / 30s RTO / p95 / Recall@5.",
			"created": time.Now().UTC().Format(time.RFC3339),
		}, "", "  ")
		if err := os.WriteFile(*outPath, b, 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "write out: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("wrote %s\n", *outPath)
	}
}

type levelSummary struct {
	Concurrency int     `json:"concurrency"`
	Requests    int     `json:"requests"`
	OK          int64   `json:"ok"`
	Fail        int64   `json:"fail"`
	ErrorRate   float64 `json:"error_rate"`
	P50Ms       float64 `json:"p50_ms"`
	P95Ms       float64 `json:"p95_ms"`
}

func runLevel(client agentpb.AgentEngineClient, concurrency, total int, timeout time.Duration) levelSummary {
	var ok, fail atomic.Int64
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
				err := oneChat(client, timeout)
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

	sort.Slice(lat, func(i, j int) bool { return lat[i] < lat[j] })
	sum := levelSummary{
		Concurrency: concurrency,
		Requests:    total,
		OK:          ok.Load(),
		Fail:        fail.Load(),
	}
	if total > 0 {
		sum.ErrorRate = float64(sum.Fail) / float64(total)
	}
	sum.P50Ms = percentileMs(lat, 0.50)
	sum.P95Ms = percentileMs(lat, 0.95)
	return sum
}

func oneChat(client agentpb.AgentEngineClient, timeout time.Duration) error {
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
	fmt.Printf("ok=%d fail=%d error_rate=%.4f p50_ms=%.1f p95_ms=%.1f\n",
		s.OK, s.Fail, s.ErrorRate, s.P50Ms, s.P95Ms)
	if s.Requests > 0 && s.Concurrency >= 500 {
		fmt.Println("note: 500-level numbers are only valid if this run completed against a real target.")
	}
}

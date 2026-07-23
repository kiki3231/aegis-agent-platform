package embed

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"time"
)

// Client 文本向量化。
type Client interface {
	Embed(ctx context.Context, texts []string) ([][]float32, error)
	Dims() int
	Name() string
}

// OpenAIClient 兼容 /v1/embeddings（DeepSeek/通义/OpenAI 等）。
type OpenAIClient struct {
	baseURL    string
	apiKey     string
	model      string
	dims       int
	batchSize  int
	httpClient *http.Client
}

func NewOpenAIClient(baseURL, apiKey, model string, dims, batchSize int) *OpenAIClient {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if batchSize <= 0 {
		batchSize = 32
	}
	if dims <= 0 {
		dims = 1536
	}
	if model == "" {
		model = "text-embedding-3-small"
	}
	return &OpenAIClient{
		baseURL:   baseURL,
		apiKey:    apiKey,
		model:     model,
		dims:      dims,
		batchSize: batchSize,
		httpClient: &http.Client{
			Timeout: 60 * time.Second,
		},
	}
}

func (c *OpenAIClient) Dims() int    { return c.dims }
func (c *OpenAIClient) Name() string { return "openai:" + c.model }

func (c *OpenAIClient) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	out := make([][]float32, 0, len(texts))
	for i := 0; i < len(texts); i += c.batchSize {
		end := i + c.batchSize
		if end > len(texts) {
			end = len(texts)
		}
		part, err := c.embedBatch(ctx, texts[i:end])
		if err != nil {
			return nil, err
		}
		out = append(out, part...)
	}
	return out, nil
}

type embedRequest struct {
	Model string   `json:"model"`
	Input []string `json:"input"`
}

type embedResponse struct {
	Data []struct {
		Embedding []float32 `json:"embedding"`
		Index     int       `json:"index"`
	} `json:"data"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (c *OpenAIClient) embedBatch(ctx context.Context, texts []string) ([][]float32, error) {
	body, err := json.Marshal(embedRequest{Model: c.model, Input: texts})
	if err != nil {
		return nil, err
	}
	url := c.baseURL + "/embeddings"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("embed http %d: %s", resp.StatusCode, truncate(string(raw), 300))
	}
	var parsed embedResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("embed decode: %w", err)
	}
	if parsed.Error != nil {
		return nil, fmt.Errorf("embed api: %s", parsed.Error.Message)
	}
	if len(parsed.Data) != len(texts) {
		return nil, fmt.Errorf("embed count mismatch: got %d want %d", len(parsed.Data), len(texts))
	}
	// API 可能乱序，按 index 归位
	out := make([][]float32, len(texts))
	for _, d := range parsed.Data {
		if d.Index < 0 || d.Index >= len(texts) {
			return nil, fmt.Errorf("embed bad index %d", d.Index)
		}
		if len(d.Embedding) != c.dims {
			return nil, fmt.Errorf("embed dims=%d want %d", len(d.Embedding), c.dims)
		}
		out[d.Index] = d.Embedding
	}
	for i, v := range out {
		if v == nil {
			return nil, fmt.Errorf("embed missing index %d", i)
		}
	}
	return out, nil
}

// MockClient 确定性伪向量（本地无 Key 联调）；维度与 pgvector 列一致。
type MockClient struct {
	dims int
}

func NewMockClient(dims int) *MockClient {
	if dims <= 0 {
		dims = 1536
	}
	return &MockClient{dims: dims}
}

func (m *MockClient) Dims() int    { return m.dims }
func (m *MockClient) Name() string { return "mock" }

func (m *MockClient) Embed(_ context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i, t := range texts {
		out[i] = mockVector(t, m.dims)
	}
	return out, nil
}

func mockVector(text string, dims int) []float32 {
	sum := sha256.Sum256([]byte(text))
	v := make([]float32, dims)
	seed := binary.BigEndian.Uint64(sum[:8])
	var norm float64
	for i := 0; i < dims; i++ {
		seed = seed*6364136223846793005 + 1
		f := float32(int64(seed>>33)%2001-1000) / 1000.0
		v[i] = f
		norm += float64(f) * float64(f)
	}
	if norm > 0 {
		inv := float32(1 / math.Sqrt(norm))
		for i := range v {
			v[i] *= inv
		}
	}
	return v
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

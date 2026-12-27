package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// openaiClient OpenAI 兼容协议客户端（DeepSeek/Qwen/OpenAI 均适用）。
// 手写而非引 SDK：仅依赖 chat/completions 一个端点，控制重试与流式解析细节。
type openaiClient struct {
	baseURL    string
	apiKey     string
	httpClient *http.Client
}

// NewOpenAIClient 创建 OpenAI 兼容客户端。
// TODO(用户手动填写): baseURL / apiKey 来自环境变量 LLM_BASE_URL / LLM_API_KEY，
// 详见 internal/config/config.go 顶部说明。
func NewOpenAIClient(baseURL, apiKey string) Client {
	return &openaiClient{
		baseURL: strings.TrimRight(baseURL, "/"),
		apiKey:  apiKey,
		// 超时依赖调用方 ctx（ReAct 循环级联取消），这里只兜底连接层
		httpClient: &http.Client{Timeout: 0, Transport: &http.Transport{
			MaxIdleConnsPerHost:   16,
			ResponseHeaderTimeout: 30 * time.Second,
		}},
	}
}

type chatCompletionRequest struct {
	Model       string         `json:"model"`
	Messages    []Message      `json:"messages"`
	Tools       []ToolSchema   `json:"tools,omitempty"`
	Temperature float64        `json:"temperature"`
	Stream      bool           `json:"stream"`
	StreamOpts  *streamOptions `json:"stream_options,omitempty"`
}

type streamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

type chatCompletionResponse struct {
	Choices []struct {
		Message struct {
			Content   string     `json:"content"`
			ToolCalls []ToolCall `json:"tool_calls"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error"`
}

type chatCompletionChunk struct {
	Choices []struct {
		Delta struct {
			Content   string `json:"content"`
			ToolCalls []struct {
				Index    int    `json:"index"`
				ID       string `json:"id"`
				Type     string `json:"type"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"delta"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error"`
}

func (c *openaiClient) Chat(ctx context.Context, req Request, onChunk func(StreamChunk)) (*Response, error) {
	stream := onChunk != nil
	body := chatCompletionRequest{
		Model:       req.Model,
		Messages:    req.Messages,
		Tools:       req.Tools,
		Temperature: req.Temperature,
		Stream:      stream,
	}
	if stream {
		body.StreamOpts = &streamOptions{IncludeUsage: true}
	}

	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("llm request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		// 不把 Authorization / API Key 写入错误；仅状态码与截断响应体。
		return nil, &HTTPStatusError{StatusCode: resp.StatusCode, Body: string(data)}
	}

	if stream {
		return c.consumeStream(resp.Body, onChunk)
	}
	return c.consumeOnce(resp.Body)
}

func (c *openaiClient) consumeOnce(r io.Reader) (*Response, error) {
	var cr chatCompletionResponse
	if err := json.NewDecoder(r).Decode(&cr); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	if cr.Error != nil {
		return nil, fmt.Errorf("llm error: %s", cr.Error.Message)
	}
	if len(cr.Choices) == 0 {
		return nil, fmt.Errorf("llm returned no choices")
	}
	out := &Response{
		Content:   cr.Choices[0].Message.Content,
		ToolCalls: cr.Choices[0].Message.ToolCalls,
	}
	if cr.Usage != nil {
		out.Usage = Usage{cr.Usage.PromptTokens, cr.Usage.CompletionTokens, cr.Usage.TotalTokens}
	}
	return out, nil
}

var (
	sseDataPrefix = []byte("data:")
	sseDone       = []byte("[DONE]")
)

// consumeStream 解析 SSE 流；文本增量实时回调，tool_calls 按 index 聚合（参数分片拼接）。
func (c *openaiClient) consumeStream(r io.Reader, onChunk func(StreamChunk)) (*Response, error) {
	out := &Response{}
	var sb strings.Builder
	toolCalls := make(map[int]*ToolCall, 4)
	maxIdx := -1
	completed := false

	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	var chunk chatCompletionChunk
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if !bytes.HasPrefix(line, sseDataPrefix) {
			continue
		}
		data := bytes.TrimSpace(line[len(sseDataPrefix):])
		if bytes.Equal(data, sseDone) {
			completed = true
			break
		}
		chunk = chatCompletionChunk{}
		if err := json.Unmarshal(data, &chunk); err != nil {
			return nil, fmt.Errorf("decode stream chunk: %w", err)
		}
		if chunk.Error != nil {
			return nil, fmt.Errorf("llm error: %s", chunk.Error.Message)
		}
		if chunk.Usage != nil {
			out.Usage = Usage{chunk.Usage.PromptTokens, chunk.Usage.CompletionTokens, chunk.Usage.TotalTokens}
		}
		if len(chunk.Choices) == 0 {
			continue
		}
		if chunk.Choices[0].FinishReason != "" {
			completed = true
		}
		delta := chunk.Choices[0].Delta
		if delta.Content != "" {
			sb.WriteString(delta.Content)
			onChunk(StreamChunk{ContentDelta: delta.Content})
		}
		for _, tc := range delta.ToolCalls {
			if tc.Index > maxIdx {
				maxIdx = tc.Index
			}
			cur, ok := toolCalls[tc.Index]
			if !ok {
				cur = &ToolCall{Type: "function"}
				toolCalls[tc.Index] = cur
			}
			if tc.ID != "" {
				cur.ID = tc.ID
			}
			if tc.Function.Name != "" {
				cur.Function.Name = tc.Function.Name
			}
			cur.Function.Arguments += tc.Function.Arguments
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read stream: %w", err)
	}
	if !completed {
		return nil, fmt.Errorf("read stream before completion: %w", io.ErrUnexpectedEOF)
	}

	out.Content = sb.String()
	if maxIdx >= 0 {
		out.ToolCalls = make([]ToolCall, 0, maxIdx+1)
		for i := 0; i <= maxIdx; i++ {
			if tc, ok := toolCalls[i]; ok {
				out.ToolCalls = append(out.ToolCalls, *tc)
			}
		}
	}
	return out, nil
}

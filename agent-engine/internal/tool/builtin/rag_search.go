package builtin

import (
	"context"
	"encoding/json"
	"fmt"

	"go.opentelemetry.io/otel/attribute"

	"github.com/agent-platform/agent-engine/internal/otelx"
	"github.com/agent-platform/agent-engine/internal/rag"
)

// NewRAGSearch 注册为 rag_search：混合检索并返回带来源引用的 JSON。
func NewRAGSearch(svc *rag.Service) func(ctx context.Context, arguments json.RawMessage) (string, error) {
	return func(ctx context.Context, arguments json.RawMessage) (string, error) {
		var args struct {
			Query string  `json:"query"`
			TopK  int     `json:"top_k"`
			KBIDs []int64 `json:"kb_ids"`
		}
		if err := json.Unmarshal(arguments, &args); err != nil {
			return "", fmt.Errorf("参数解析失败: %w", err)
		}
		if args.Query == "" {
			return "", fmt.Errorf("query 不能为空")
		}
		kbIDs := args.KBIDs
		if len(kbIDs) == 0 {
			kbIDs = rag.KBIDsFrom(ctx)
		}
		if len(kbIDs) == 0 {
			return "", fmt.Errorf("kb_ids 为空：请在 Agent 定义中配置知识库，或在参数中传入 kb_ids")
		}
		if args.TopK <= 0 {
			args.TopK = 5
		}

		kbAttr := fmt.Sprintf("%v", kbIDs)
		ctx, span := otelx.Start(ctx, otelx.SpanRAGSearch,
			attribute.String("kb.id", kbAttr),
			attribute.Int("rag.top_k", args.TopK),
		)
		hits, err := svc.Search(ctx, rag.Query{Text: args.Query, KBIDs: kbIDs, TopK: args.TopK})
		otelx.End(span, err)
		if err != nil {
			return "", err
		}

		payload := map[string]any{
			"results": hits,
			"count":   len(hits),
		}
		b, err := json.Marshal(payload)
		if err != nil {
			return "", err
		}
		return string(b), nil
	}
}

package rag

import "context"

type kbCtxKey struct{}

// WithKBIDs 将 Agent 定义中的知识库 ID 注入 ctx，供 rag_search 默认使用。
func WithKBIDs(ctx context.Context, ids []int64) context.Context {
	if len(ids) == 0 {
		return ctx
	}
	cp := append([]int64(nil), ids...)
	return context.WithValue(ctx, kbCtxKey{}, cp)
}

// KBIDsFrom 读取 ctx 中的默认 kb_ids。
func KBIDsFrom(ctx context.Context) []int64 {
	v, _ := ctx.Value(kbCtxKey{}).([]int64)
	return v
}

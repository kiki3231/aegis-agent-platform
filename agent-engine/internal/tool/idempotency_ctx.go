package tool

import "context"

type idempotencyKeyCtx struct{}

// WithIdempotencyKey 将幂等键放入 ctx，供 HTTP 工具透传 Idempotency-Key 头。
func WithIdempotencyKey(ctx context.Context, key string) context.Context {
	if key == "" {
		return ctx
	}
	return context.WithValue(ctx, idempotencyKeyCtx{}, key)
}

// IdempotencyKeyFromContext 读取执行器注入的幂等键。
func IdempotencyKeyFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	v, _ := ctx.Value(idempotencyKeyCtx{}).(string)
	return v
}

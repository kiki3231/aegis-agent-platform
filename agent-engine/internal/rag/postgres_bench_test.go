package rag

import (
	"fmt"
	"strings"
	"testing"
)

func legacyVectorLiteral(v []float32) string {
	var b strings.Builder
	b.WriteByte('[')
	for i, x := range v {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, "%.8f", x)
	}
	b.WriteByte(']')
	return b.String()
}

func makeSampleVec(dim int) []float32 {
	v := make([]float32, dim)
	for i := range v {
		v[i] = float32(i) * 0.000123
	}
	return v
}

func BenchmarkVectorLiteralLegacy1536(b *testing.B) {
	v := makeSampleVec(1536)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = legacyVectorLiteral(v)
	}
}

func BenchmarkVectorLiteralOptimized1536(b *testing.B) {
	v := makeSampleVec(1536)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_, _ = vectorLiteral(v)
	}
}

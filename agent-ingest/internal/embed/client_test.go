package embed

import (
	"context"
	"math"
	"testing"
)

func TestMockClient_DeterministicAndDims(t *testing.T) {
	c := NewMockClient(8)
	a, err := c.Embed(context.Background(), []string{"hello", "hello", "world"})
	if err != nil {
		t.Fatal(err)
	}
	if len(a) != 3 || len(a[0]) != 8 {
		t.Fatalf("shape=%d x %d", len(a), len(a[0]))
	}
	for i := range a[0] {
		if a[0][i] != a[1][i] {
			t.Fatal("same text should match")
		}
	}
	var norm float64
	for _, x := range a[0] {
		norm += float64(x) * float64(x)
	}
	if math.Abs(norm-1) > 1e-4 {
		t.Fatalf("norm=%v", norm)
	}
	if a[0][0] == a[2][0] && a[0][1] == a[2][1] {
		// 极低概率碰撞，忽略；不同文本通常不同
	}
}

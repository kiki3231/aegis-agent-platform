package store

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

func TestVectorLiteralPreservesDecimalRepresentation(t *testing.T) {
	values := []float32{0, float32(math.Copysign(0, -1)), 1, -1, 0.123456789, math.SmallestNonzeroFloat32, math.MaxFloat32, -math.MaxFloat32}
	for i := range 1536 {
		values = append(values, float32(i-768)/1536)
	}
	var want strings.Builder
	want.WriteByte('[')
	for i, value := range values {
		if i > 0 {
			want.WriteByte(',')
		}
		fmt.Fprintf(&want, "%.8f", value)
	}
	want.WriteByte(']')
	got, err := vectorLiteral(values)
	if err != nil {
		t.Fatal(err)
	}
	if got != want.String() {
		t.Fatal("vector decimal representation changed")
	}
	if _, err := vectorLiteral(nil); err == nil {
		t.Fatal("empty vector accepted")
	}
}

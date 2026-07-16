package server

import "testing"

func TestShouldEmitSeq(t *testing.T) {
	cases := []struct {
		n, resume int64
		want      bool
	}{
		{1, 0, true},
		{5, 0, true},
		{5, 5, false},
		{6, 5, true},
		{1, 10, false},
	}
	for _, c := range cases {
		if got := shouldEmitSeq(c.n, c.resume); got != c.want {
			t.Fatalf("shouldEmitSeq(%d,%d)=%v want %v", c.n, c.resume, got, c.want)
		}
	}
}

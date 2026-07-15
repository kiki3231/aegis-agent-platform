package builtin

import (
	"context"
	"encoding/json"
	"testing"
)

func TestCalculator(t *testing.T) {
	cases := []struct {
		expr    string
		want    string
		wantErr bool
	}{
		{"1+1", "2", false},
		{"(2+3)*4", "20", false},
		{"10/4", "2.5", false},
		{"2^10", "1024", false},
		{"10%3", "1", false},
		{"-5+3", "-2", false},
		{"1/0", "", true},
		{"1+", "", true},
		{"abc", "", true},
		{"", "", true},
	}
	for _, c := range cases {
		args, _ := json.Marshal(map[string]string{"expression": c.expr})
		got, err := Calculator(context.Background(), args)
		if c.wantErr {
			if err == nil {
				t.Errorf("expr %q: 期望报错，实际得到 %q", c.expr, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("expr %q: 意外错误 %v", c.expr, err)
			continue
		}
		if got != c.want {
			t.Errorf("expr %q: 期望 %s 实际 %s", c.expr, c.want, got)
		}
	}
}

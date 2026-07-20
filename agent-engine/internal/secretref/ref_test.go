package secretref

import (
	"errors"
	"testing"
)

func TestValidate(t *testing.T) {
	cases := []struct {
		ref string
		ok  bool
	}{
		{"", true},
		{"env:LLM_API_KEY", true},
		{"env:TOOL_HTTP_TOKEN", true},
		{"env:", false},
		{"env:lowercase", false},
		{"vault:secret/foo", false},
		{"sk-plaintext", false},
		{"env:1ABC", false},
	}
	for _, tc := range cases {
		err := Validate(tc.ref)
		if tc.ok && err != nil {
			t.Fatalf("Validate(%q)=%v", tc.ref, err)
		}
		if !tc.ok && err == nil {
			t.Fatalf("Validate(%q) want error", tc.ref)
		}
	}
}

func TestResolveEnv(t *testing.T) {
	t.Setenv("AEGIS_TEST_SECRET", "s3cr3t")
	v, err := Resolve("env:AEGIS_TEST_SECRET")
	if err != nil || v != "s3cr3t" {
		t.Fatalf("got %q err=%v", v, err)
	}
	_, err = Resolve("env:AEGIS_MISSING_SECRET")
	if !errors.Is(err, ErrUnresolved) {
		t.Fatalf("want ErrUnresolved, got %v", err)
	}
}

package toolinv

import "testing"

func TestHappyPath(t *testing.T) {
	path := []Status{Prepared, Running, Succeeded}
	for i := 0; i < len(path)-1; i++ {
		if err := ValidateTransition(path[i], path[i+1]); err != nil {
			t.Fatalf("expected %s -> %s: %v", path[i], path[i+1], err)
		}
	}
}

func TestUnknownPath(t *testing.T) {
	if err := ValidateTransition(Prepared, Running); err != nil {
		t.Fatal(err)
	}
	if err := ValidateTransition(Running, Unknown); err != nil {
		t.Fatal(err)
	}
	if AllowsAutoRetry(Unknown) {
		t.Fatal("UNKNOWN must not allow auto retry")
	}
	if !AllowsAutoRetry(Failed) {
		t.Fatal("FAILED should allow controlled retry")
	}
}

func TestIllegalTransitions(t *testing.T) {
	cases := [][2]Status{
		{Succeeded, Running},
		{Unknown, Running},
		{Unknown, Failed},
		{Failed, Succeeded},
		{Prepared, Succeeded},
		{Prepared, Unknown},
		{Running, Prepared},
	}
	for _, c := range cases {
		if CanTransition(c[0], c[1]) {
			t.Fatalf("expected illegal: %s -> %s", c[0], c[1])
		}
	}
}

func TestClassifyOutcome(t *testing.T) {
	if ClassifyOutcome(nil, true) != Succeeded {
		t.Fatal("nil err")
	}
	err := contextDeadlineErr()
	if ClassifyOutcome(err, true) != Unknown {
		t.Fatalf("side-effect timeout -> UNKNOWN, got %s", ClassifyOutcome(err, true))
	}
	if ClassifyOutcome(err, false) != Failed {
		t.Fatal("read-only timeout -> FAILED")
	}
}

func contextDeadlineErr() error {
	return errWithMsg("工具 x 超时(1s): context deadline exceeded")
}

type errWithMsg string

func (e errWithMsg) Error() string { return string(e) }

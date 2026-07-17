package runstatus

import "testing"

func TestHappyPath(t *testing.T) {
	path := []Status{Pending, Running, Succeeded}
	for i := 0; i < len(path)-1; i++ {
		if err := Transition(path[i], path[i+1]); err != nil {
			t.Fatalf("expected %s -> %s allowed: %v", path[i], path[i+1], err)
		}
	}
}

func TestConfirmPath(t *testing.T) {
	steps := [][2]Status{
		{Pending, Running},
		{Running, WaitingConfirm},
		{WaitingConfirm, Running},
		{Running, Succeeded},
	}
	for _, s := range steps {
		if err := Transition(s[0], s[1]); err != nil {
			t.Fatalf("%s -> %s: %v", s[0], s[1], err)
		}
	}
}

func TestRecoverPath(t *testing.T) {
	if err := Transition(Running, Recovering); err != nil {
		t.Fatal(err)
	}
	if err := Transition(Recovering, Running); err != nil {
		t.Fatal(err)
	}
}

func TestIllegalTransitions(t *testing.T) {
	cases := [][2]Status{
		{Succeeded, Running},
		{Failed, Running},
		{Cancelled, Pending},
		{Pending, Succeeded},
		{Running, Pending},
		{WaitingConfirm, Succeeded},
		{Pending, Pending},
	}
	for _, c := range cases {
		if CanTransition(c[0], c[1]) {
			t.Fatalf("expected illegal: %s -> %s", c[0], c[1])
		}
	}
}

func TestTerminal(t *testing.T) {
	if !Terminal(Succeeded) || !Terminal(Failed) || !Terminal(Cancelled) {
		t.Fatal("terminal statuses")
	}
	if Terminal(Running) || Terminal(Pending) || Terminal(Recovering) || Terminal(WaitingConfirm) {
		t.Fatal("non-terminal statuses")
	}
}

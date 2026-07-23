package consumer

import "testing"

func TestSplitBrokers(t *testing.T) {
	got := SplitBrokers(" localhost:9094 , kafka:9092 ,, ")
	if len(got) != 2 || got[0] != "localhost:9094" || got[1] != "kafka:9092" {
		t.Fatalf("got=%v", got)
	}
}

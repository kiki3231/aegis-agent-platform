package eval

import "testing"

func TestRecallAtKAndMRR(t *testing.T) {
	gold := []int64{10, 20}
	if RecallAtK([]int64{1, 10, 3}, gold, 5) != 1 {
		t.Fatal("recall miss")
	}
	if RecallAtK([]int64{1, 2, 3}, gold, 5) != 0 {
		t.Fatal("recall false positive")
	}
	if MRR([]int64{7, 10}, gold) != 0.5 {
		t.Fatalf("mrr")
	}
	if MRR([]int64{1, 2}, gold) != 0 {
		t.Fatal("mrr zero")
	}
}

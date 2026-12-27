package consumer

import (
	"testing"
	"time"

	"github.com/segmentio/kafka-go"
)

func TestNewRunnerDiscoversPartitionsAfterInitialGroupAssignment(t *testing.T) {
	runner := NewRunner(Config{Brokers: []string{"127.0.0.1:1"}, Topic: "created-after-start", GroupID: "discovery-regression", MaxWait: time.Second}, nil, nil)
	defer runner.Close()
	configuration := runner.Reader.(*kafka.Reader).Config()
	if !configuration.WatchPartitionChanges {
		t.Fatal("consumer must watch partition changes so a newly created topic cannot leave it assigned zero partitions forever")
	}
}

func TestSplitBrokers(t *testing.T) {
	got := SplitBrokers(" localhost:9094 , kafka:9092 ,, ")
	if len(got) != 2 || got[0] != "localhost:9094" || got[1] != "kafka:9092" {
		t.Fatalf("got=%v", got)
	}
}

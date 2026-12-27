//go:build kafkaintegration

package consumer

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/segmentio/kafka-go"
)

// This test creates only a uniquely named topic and consumer group. Run against
// a disposable Kafka broker on its Docker network, never a shared cluster.
func TestRunnerDiscoversNewKafkaPartitions(t *testing.T) {
	brokers := SplitBrokers(os.Getenv("KAFKA_TEST_BROKERS"))
	if len(brokers) == 0 {
		t.Fatal("kafkaintegration requires KAFKA_TEST_BROKERS pointing to a disposable broker")
	}
	topic := fmt.Sprintf("verify-partition-discovery-%d", time.Now().UnixNano())
	client := &kafka.Client{Addr: kafka.TCP(brokers...), Timeout: 10 * time.Second}
	ctx, cancel := context.WithTimeout(context.Background(), 70*time.Second)
	defer cancel()
	response, err := client.CreateTopics(ctx, &kafka.CreateTopicsRequest{Topics: []kafka.TopicConfig{{Topic: topic, NumPartitions: 1, ReplicationFactor: 1}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := response.Errors[topic]; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupContext, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		deleted, err := client.DeleteTopics(cleanupContext, &kafka.DeleteTopicsRequest{Topics: []string{topic}})
		if err != nil {
			t.Error(err)
		} else if err := deleted.Errors[topic]; err != nil {
			t.Error(err)
		}
	})
	received := make(chan string, 2)
	runner := NewRunner(Config{Brokers: brokers, Topic: topic, GroupID: topic, MaxWait: 100 * time.Millisecond}, handlerFunc(func(_ context.Context, raw []byte) error {
		received <- string(raw)
		return nil
	}), slog.New(slog.NewTextHandler(io.Discard, nil)))
	defer runner.Close()
	go runner.Run(ctx)
	write := func(partition int, value string) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for {
			connection, err := kafka.DialLeader(ctx, "tcp", brokers[0], topic, partition)
			if err == nil {
				_ = connection.SetWriteDeadline(deadline)
				_, err = connection.WriteMessages(kafka.Message{Value: []byte(value)})
				_ = connection.Close()
			}
			if err == nil {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("write partition %d: %v", partition, err)
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	wait := func(want string) {
		t.Helper()
		select {
		case got := <-received:
			if got != want {
				t.Fatalf("received %q, want %q", got, want)
			}
		case <-time.After(25 * time.Second):
			t.Fatalf("consumer did not discover %s within 25s", strings.TrimSpace(want))
		}
	}
	write(0, "initial partition")
	wait("initial partition")
	expanded, err := client.CreatePartitions(ctx, &kafka.CreatePartitionsRequest{Topics: []kafka.TopicPartitionsConfig{{Name: topic, Count: 2}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := expanded.Errors[topic]; err != nil {
		t.Fatal(err)
	}
	write(1, "new partition")
	wait("new partition")
}

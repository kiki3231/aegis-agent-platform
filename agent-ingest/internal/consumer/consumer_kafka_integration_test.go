//go:build kafkaintegration

package consumer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/segmentio/kafka-go"
)

func TestRunnerWaitsForTopicCreatedAfterStartup(t *testing.T) {
	brokers := SplitBrokers(os.Getenv("KAFKA_TEST_BROKERS"))
	if len(brokers) == 0 {
		t.Fatal("kafkaintegration requires KAFKA_TEST_BROKERS pointing to a disposable broker")
	}
	topic := fmt.Sprintf("verify-late-topic-%d", time.Now().UnixNano())
	client := &kafka.Client{Addr: kafka.TCP(brokers...), Timeout: 5 * time.Second}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		response, err := client.DeleteTopics(cleanup, &kafka.DeleteTopicsRequest{Topics: []string{topic}})
		if err != nil {
			t.Error(err)
		} else if err := response.Errors[topic]; err != nil && !errors.Is(err, kafka.UnknownTopicOrPartition) {
			t.Error(err)
		}
	})
	received := make(chan string, 1)
	runner := NewRunner(Config{Brokers: brokers, Topic: topic, GroupID: topic, MaxWait: 100 * time.Millisecond}, handlerFunc(func(_ context.Context, raw []byte) error {
		received <- string(raw)
		return nil
	}), slog.New(slog.NewTextHandler(io.Discard, nil)))
	defer runner.Close()
	go runner.Run(ctx)
	// The consumer is already running. No producer or provisioning request has
	// run yet, so even an auto-create-enabled broker must still lack this topic.
	time.Sleep(2 * time.Second)
	metadata, err := client.Metadata(ctx, &kafka.MetadataRequest{Topics: []string{topic}})
	if err != nil {
		t.Fatal(err)
	}
	for _, candidate := range metadata.Topics {
		if candidate.Name == topic && candidate.Error == nil && len(candidate.Partitions) != 0 {
			t.Fatal("consumer joined before topic readiness and triggered topic creation")
		}
	}
	t.Log("Runner is running while the topic is absent")
	created, err := client.CreateTopics(ctx, &kafka.CreateTopicsRequest{Topics: []kafka.TopicConfig{{Topic: topic, NumPartitions: 1, ReplicationFactor: 1}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := created.Errors[topic]; err != nil {
		t.Fatal(err)
	}
	t.Log("external provisioning created the topic after Runner startup")
	connection, err := kafka.DialLeader(ctx, "tcp", brokers[0], topic, 0)
	if err != nil {
		t.Fatal(err)
	}
	_ = connection.SetWriteDeadline(time.Now().Add(5 * time.Second))
	_, err = connection.WriteMessages(kafka.Message{Value: []byte("created after consumer startup")})
	_ = connection.Close()
	if err != nil {
		t.Fatal(err)
	}
	select {
	case message := <-received:
		if message != "created after consumer startup" {
			t.Fatalf("unexpected message %q", message)
		}
	case <-time.After(25 * time.Second):
		t.Fatal("consumer did not recover after the previously absent topic was created")
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		offsets, err := client.OffsetFetch(ctx, &kafka.OffsetFetchRequest{GroupID: topic, Topics: map[string][]int{topic: {0}}})
		if err == nil && offsets.Error == nil {
			for _, partition := range offsets.Topics[topic] {
				if partition.Error == nil && partition.CommittedOffset == 1 {
					t.Log("message consumed and committed offset 1 persisted in Kafka")
					return
				}
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("message was not committed after handling: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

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

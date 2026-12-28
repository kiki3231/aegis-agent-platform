package consumer

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/segmentio/kafka-go"
)

type metadataFunc func(context.Context, *kafka.MetadataRequest) (*kafka.MetadataResponse, error)

func (f metadataFunc) Metadata(ctx context.Context, request *kafka.MetadataRequest) (*kafka.MetadataResponse, error) {
	return f(ctx, request)
}

func testTopicReader(t *testing.T) *topicReader {
	t.Helper()
	reader := newTopicReader(kafka.ReaderConfig{Brokers: []string{"127.0.0.1:1"}, Topic: "late-topic", GroupID: "test-group"}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	reader.interval = time.Millisecond
	t.Cleanup(func() { _ = reader.Close() })
	return reader
}

func readyMetadata() *kafka.MetadataResponse {
	return &kafka.MetadataResponse{Topics: []kafka.Topic{{Name: "late-topic", Partitions: []kafka.Partition{{ID: 0, Leader: kafka.Broker{Host: "broker", Port: 9092}}}}}}
}

func TestTopicReaderWaitsForUsableMetadataBeforeJoining(t *testing.T) {
	reader := testTopicReader(t)
	calls, joined := 0, 0
	reader.metadata = metadataFunc(func(_ context.Context, request *kafka.MetadataRequest) (*kafka.MetadataResponse, error) {
		calls++
		if len(request.Topics) != 1 || request.Topics[0] != "late-topic" {
			t.Fatalf("unexpected metadata topics %v", request.Topics)
		}
		switch calls {
		case 1:
			return &kafka.MetadataResponse{Topics: []kafka.Topic{{Name: "late-topic", Error: kafka.UnknownTopicOrPartition}}}, nil
		case 2:
			return &kafka.MetadataResponse{Topics: []kafka.Topic{{Name: "late-topic"}}}, nil
		case 3:
			return &kafka.MetadataResponse{Topics: []kafka.Topic{{Name: "late-topic", Partitions: []kafka.Partition{{ID: 0}}}}}, nil
		default:
			return readyMetadata(), nil
		}
	})
	reader.factory = func(configuration kafka.ReaderConfig) MessageReader {
		joined++
		if calls != 4 {
			t.Fatalf("joined after %d metadata calls, want 4", calls)
		}
		return &messageReader{messages: []kafka.Message{{Offset: 0, Value: []byte("ready")}}}
	}
	message, err := reader.FetchMessage(context.Background())
	if err != nil || string(message.Value) != "ready" || joined != 1 {
		t.Fatalf("message=%q err=%v joins=%d", message.Value, err, joined)
	}
	if err := reader.CommitMessages(context.Background(), message); err != nil {
		t.Fatal(err)
	}
}

func TestTopicReaderReturnsPermanentMetadataErrors(t *testing.T) {
	for _, permanent := range []error{kafka.TopicAuthorizationFailed, kafka.InvalidTopic, errors.New("invalid metadata response")} {
		t.Run(permanent.Error(), func(t *testing.T) {
			reader := testTopicReader(t)
			reader.metadata = metadataFunc(func(context.Context, *kafka.MetadataRequest) (*kafka.MetadataResponse, error) { return nil, permanent })
			reader.factory = func(kafka.ReaderConfig) MessageReader {
				t.Fatal("joined group after permanent metadata failure")
				return nil
			}
			_, err := reader.FetchMessage(context.Background())
			if !errors.Is(err, permanent) {
				t.Fatalf("error=%v, want %v", err, permanent)
			}
		})
	}
}

func TestTopicReaderRetriesNetworkFailure(t *testing.T) {
	reader := testTopicReader(t)
	calls := 0
	reader.metadata = metadataFunc(func(context.Context, *kafka.MetadataRequest) (*kafka.MetadataResponse, error) {
		calls++
		if calls == 1 {
			return nil, &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}
		}
		return readyMetadata(), nil
	})
	reader.factory = func(kafka.ReaderConfig) MessageReader { return &messageReader{messages: []kafka.Message{{Offset: 7}}} }
	message, err := reader.FetchMessage(context.Background())
	if err != nil || message.Offset != 7 || calls != 2 {
		t.Fatalf("message=%v error=%v attempts=%d", message, err, calls)
	}
}

func TestTopicReaderCloseCancelsReadinessAndIsIdempotent(t *testing.T) {
	reader := testTopicReader(t)
	entered := make(chan struct{})
	reader.metadata = metadataFunc(func(ctx context.Context, _ *kafka.MetadataRequest) (*kafka.MetadataResponse, error) {
		close(entered)
		<-ctx.Done()
		return nil, ctx.Err()
	})
	var joined atomic.Int32
	reader.factory = func(kafka.ReaderConfig) MessageReader { joined.Add(1); return &messageReader{} }
	done := make(chan error, 1)
	go func() { _, err := reader.FetchMessage(context.Background()); done <- err }()
	<-entered
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) || joined.Load() != 0 {
			t.Fatalf("closed readiness error=%v joined=%d", err, joined.Load())
		}
	case <-time.After(time.Second):
		t.Fatal("Close leaked the pending metadata wait")
	}
}

func TestConcurrentFetchCancellationDoesNotWaitForOtherInitialization(t *testing.T) {
	reader := testTopicReader(t)
	entered := make(chan struct{})
	reader.metadata = metadataFunc(func(ctx context.Context, _ *kafka.MetadataRequest) (*kafka.MetadataResponse, error) {
		close(entered)
		<-ctx.Done()
		return nil, ctx.Err()
	})
	firstDone := make(chan struct{})
	go func() { _, _ = reader.FetchMessage(context.Background()); close(firstDone) }()
	<-entered
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := reader.FetchMessage(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("concurrent canceled fetch error=%v", err)
	}
	_ = reader.Close()
	select {
	case <-firstDone:
	case <-time.After(time.Second):
		t.Fatal("pending first initialization did not exit after Close")
	}
}

type countedReader struct {
	messageReader
	closed int
}

func (r *countedReader) Close() error { r.closed++; return nil }

func TestTopicReaderOwnsAndClosesItsInitializedReaderOnce(t *testing.T) {
	reader := testTopicReader(t)
	reader.metadata = metadataFunc(func(context.Context, *kafka.MetadataRequest) (*kafka.MetadataResponse, error) {
		return readyMetadata(), nil
	})
	inner := &countedReader{}
	reader.factory = func(kafka.ReaderConfig) MessageReader { return inner }
	if _, err := reader.FetchMessage(context.Background()); !errors.Is(err, io.EOF) {
		t.Fatalf("fetch error=%v", err)
	}
	for range 2 {
		if err := reader.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if inner.closed != 1 {
		t.Fatalf("owned reader closed %d times", inner.closed)
	}
	if err := reader.CommitMessages(context.Background(), kafka.Message{}); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("commit after close error=%v", err)
	}
}

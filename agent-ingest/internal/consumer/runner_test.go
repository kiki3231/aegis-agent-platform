package consumer

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"testing"

	"github.com/segmentio/kafka-go"

	"github.com/agent-platform/agent-ingest/internal/ingest"
)

type messageReader struct {
	messages  []kafka.Message
	committed []int64
	commitErr error
}

func (r *messageReader) FetchMessage(context.Context) (kafka.Message, error) {
	if len(r.messages) == 0 {
		return kafka.Message{}, io.EOF
	}
	m := r.messages[0]
	r.messages = r.messages[1:]
	return m, nil
}
func (r *messageReader) CommitMessages(_ context.Context, messages ...kafka.Message) error {
	if r.commitErr != nil {
		return r.commitErr
	}
	for _, m := range messages {
		r.committed = append(r.committed, m.Offset)
	}
	return nil
}
func (r *messageReader) Close() error { return nil }

type handlerFunc func(context.Context, []byte) error

func (f handlerFunc) Handle(ctx context.Context, raw []byte) error { return f(ctx, raw) }

func TestRunnerRetriesFailedMessageBeforeCommittingLaterOffset(t *testing.T) {
	reader := &messageReader{messages: []kafka.Message{
		{Topic: "doc.ingest", Partition: 0, Offset: 10, Value: []byte("first")},
		{Topic: "doc.ingest", Partition: 0, Offset: 11, Value: []byte("second")},
	}}
	var handled []string
	runner := &Runner{Reader: reader, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Handler: handlerFunc(func(_ context.Context, raw []byte) error {
		handled = append(handled, string(raw))
		if len(handled) == 1 {
			return errors.New("temporary database failure")
		}
		return nil
	})}
	if err := runner.Run(context.Background()); !errors.Is(err, io.EOF) {
		t.Fatalf("Run error = %v", err)
	}
	if want := []string{"first", "first", "second"}; !reflect.DeepEqual(handled, want) {
		t.Fatalf("handled = %v, want %v", handled, want)
	}
	if want := []int64{10, 11}; !reflect.DeepEqual(reader.committed, want) {
		t.Fatalf("committed = %v, want %v", reader.committed, want)
	}
}

func TestRunnerCommitsPermanentFailureAndContinues(t *testing.T) {
	reader := &messageReader{messages: []kafka.Message{{Offset: 1}, {Offset: 2}}}
	calls := 0
	runner := &Runner{Reader: reader, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Handler: handlerFunc(func(context.Context, []byte) error {
		calls++
		if calls == 1 {
			return &ingest.PermanentError{Err: errors.New("invalid message")}
		}
		return nil
	})}
	if err := runner.Run(context.Background()); !errors.Is(err, io.EOF) {
		t.Fatalf("Run error = %v", err)
	}
	if calls != 2 || !reflect.DeepEqual(reader.committed, []int64{1, 2}) {
		t.Fatalf("calls = %d, committed = %v", calls, reader.committed)
	}
}

func TestRunnerCancelsFailedMessageWithoutCommit(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reader := &messageReader{messages: []kafka.Message{{Offset: 1}}}
	runner := &Runner{Reader: reader, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Handler: handlerFunc(func(context.Context, []byte) error {
		cancel()
		return errors.New("temporary failure")
	})}
	if err := runner.Run(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Run error = %v", err)
	}
	if len(reader.committed) != 0 {
		t.Fatalf("committed = %v", reader.committed)
	}
}

func TestRunnerStopsWhenCommitFails(t *testing.T) {
	wantErr := errors.New("commit failure")
	reader := &messageReader{messages: []kafka.Message{{Offset: 1}, {Offset: 2}}, commitErr: wantErr}
	calls := 0
	runner := &Runner{Reader: reader, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Handler: handlerFunc(func(context.Context, []byte) error { calls++; return nil })}
	if err := runner.Run(context.Background()); !errors.Is(err, wantErr) {
		t.Fatalf("Run error = %v", err)
	}
	if calls != 1 {
		t.Fatalf("handled %d messages after failed commit", calls)
	}
}

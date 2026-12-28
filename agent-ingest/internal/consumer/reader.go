package consumer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"sync"
	"time"

	"github.com/segmentio/kafka-go"
)

type metadataClient interface {
	Metadata(context.Context, *kafka.MetadataRequest) (*kafka.MetadataResponse, error)
}

// topicReader joins the consumer group only after its topic has usable
// partitions. kafka-go can otherwise retain an empty initial assignment even
// with partition watching enabled if its watch baseline observes newer metadata.
type topicReader struct {
	configuration kafka.ReaderConfig
	metadata      metadataClient
	transport     *kafka.Transport
	log           *slog.Logger
	interval      time.Duration
	factory       func(kafka.ReaderConfig) MessageReader
	lifetime      context.Context
	cancel        context.CancelFunc
	initialize    chan struct{}
	mutex         sync.Mutex
	reader        MessageReader
	closed        bool
}

func newTopicReader(configuration kafka.ReaderConfig, log *slog.Logger) *topicReader {
	if err := configuration.Validate(); err != nil {
		panic(err) // Preserve kafka.NewReader's configuration validation contract.
	}
	lifetime, cancel := context.WithCancel(context.Background())
	transport := &kafka.Transport{MetadataTopics: []string{configuration.Topic}, MetadataTTL: time.Second}
	return &topicReader{
		configuration: configuration, transport: transport,
		metadata: &kafka.Client{Addr: kafka.TCP(configuration.Brokers...), Timeout: 5 * time.Second, Transport: transport},
		log:      log, interval: time.Second, lifetime: lifetime, cancel: cancel,
		initialize: make(chan struct{}, 1),
		factory:    func(configuration kafka.ReaderConfig) MessageReader { return kafka.NewReader(configuration) },
	}
}

func (r *topicReader) FetchMessage(ctx context.Context) (kafka.Message, error) {
	fetchContext, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(r.lifetime, cancel)
	defer stop()
	defer cancel()
	reader, err := r.initializedReader(fetchContext)
	if err != nil {
		return kafka.Message{}, err
	}
	return reader.FetchMessage(fetchContext)
}

func (r *topicReader) initializedReader(ctx context.Context) (MessageReader, error) {
	select {
	case r.initialize <- struct{}{}:
		defer func() { <-r.initialize }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	r.mutex.Lock()
	reader, closed := r.reader, r.closed
	r.mutex.Unlock()
	if closed {
		return nil, io.EOF
	}
	if reader != nil {
		return reader, nil
	}
	defer r.transport.CloseIdleConnections()
	if err := r.waitForTopic(ctx); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.mutex.Lock()
	defer r.mutex.Unlock()
	if r.closed {
		return nil, io.EOF
	}
	r.reader = r.factory(r.configuration)
	return r.reader, nil
}

func (r *topicReader) waitForTopic(ctx context.Context) error {
	for {
		response, err := r.metadata.Metadata(ctx, &kafka.MetadataRequest{Topics: []string{r.configuration.Topic}})
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err == nil {
			var ready bool
			ready, err = topicPartitionsReady(response, r.configuration.Topic)
			if ready {
				return nil
			}
		}
		if err != nil && !retryMetadata(err) {
			return fmt.Errorf("kafka_topic_metadata topic=%q: %w", r.configuration.Topic, err)
		}
		if err != nil {
			r.log.Warn("kafka_topic_wait", "topic", r.configuration.Topic, "err", err)
		}
		timer := time.NewTimer(r.interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

func topicPartitionsReady(response *kafka.MetadataResponse, topic string) (bool, error) {
	if response == nil {
		return false, errors.New("empty Kafka metadata response")
	}
	for _, candidate := range response.Topics {
		if candidate.Name != topic {
			continue
		}
		if candidate.Error != nil {
			return false, candidate.Error
		}
		if len(candidate.Partitions) == 0 {
			return false, nil
		}
		for _, partition := range candidate.Partitions {
			if partition.Error != nil {
				return false, partition.Error
			}
			if partition.Leader.Host == "" || partition.Leader.Port <= 0 {
				return false, nil
			}
		}
		return true, nil
	}
	return false, nil
}

func retryMetadata(err error) bool {
	var kafkaError kafka.Error
	if errors.As(err, &kafkaError) {
		return kafkaError.Temporary()
	}
	var networkError net.Error
	return errors.As(err, &networkError) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
}

func (r *topicReader) CommitMessages(ctx context.Context, messages ...kafka.Message) error {
	r.mutex.Lock()
	reader, closed := r.reader, r.closed
	r.mutex.Unlock()
	if closed {
		return io.ErrClosedPipe
	}
	if reader == nil {
		return errors.New("Kafka reader has not joined the consumer group")
	}
	return reader.CommitMessages(ctx, messages...)
}

func (r *topicReader) Close() error {
	r.mutex.Lock()
	if r.closed {
		r.mutex.Unlock()
		return nil
	}
	r.closed = true
	r.cancel()
	reader := r.reader
	r.mutex.Unlock()
	defer r.transport.CloseIdleConnections()
	if reader != nil {
		return reader.Close()
	}
	return nil
}

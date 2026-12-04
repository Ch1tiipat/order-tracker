package kafkabus

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/segmentio/kafka-go"

	"order-tracker/internal/events"
	"order-tracker/internal/worker"
)

// Consumer reads orders.created as a member of a consumer group.
// It implements worker.Reader.
type Consumer struct {
	reader *kafka.Reader
}

// NewConsumer joins groupID on the orders.created topic. Like the
// publisher it connects lazily, on the first FetchMessage.
func NewConsumer(brokers []string, groupID string, logger *slog.Logger) *Consumer {
	return &Consumer{reader: kafka.NewReader(kafka.ReaderConfig{
		Brokers: brokers,
		GroupID: groupID,
		Topic:   events.TopicOrderCreated,
		// 0 = CommitMessages commits right away and returns its result
		// (synchronous). This is already the default; it is written here
		// because the worker depends on it.
		CommitInterval: 0,
		// A new group starts from the oldest message (also the default), so
		// events sent before the first worker started are not skipped.
		StartOffset: kafka.FirstOffset,
		// Problems inside kafka-go (broker down, rebalance errors) go to our log.
		ErrorLogger: kafka.LoggerFunc(func(msg string, args ...any) {
			logger.Warn("kafka reader", "detail", fmt.Sprintf(msg, args...))
		}),
	})}
}

// FetchMessage returns the next message without committing it.
// ReadMessage is not used on purpose: with a GroupID it commits before the
// message is processed, which could lose an event if the worker crashes.
func (c *Consumer) FetchMessage(ctx context.Context) (worker.Message, error) {
	m, err := c.reader.FetchMessage(ctx)
	if err != nil {
		return worker.Message{}, err
	}
	return worker.Message{Topic: m.Topic, Partition: m.Partition, Offset: m.Offset, Key: m.Key, Value: m.Value}, nil
}

// CommitMessage commits the offset of msg for the group.
func (c *Consumer) CommitMessage(ctx context.Context, msg worker.Message) error {
	return c.reader.CommitMessages(ctx, kafka.Message{Topic: msg.Topic, Partition: msg.Partition, Offset: msg.Offset})
}

// Close leaves the reader. Call it when the process exits.
func (c *Consumer) Close() error {
	return c.reader.Close()
}

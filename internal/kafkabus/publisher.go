// Package kafkabus connects the program to Kafka with
// github.com/segmentio/kafka-go. It turns order data into messages and
// back; the rules of what to do with an event live in other packages.
package kafkabus

import (
	"context"
	"fmt"
	"time"

	"github.com/segmentio/kafka-go"

	"order-tracker/internal/events"
	"order-tracker/internal/order"
)

// Publisher sends orders.created events. It implements httpapi.EventPublisher.
type Publisher struct {
	writer  *kafka.Writer
	timeout time.Duration
}

// NewPublisher creates a Publisher. Like the Mongo and Redis clients it does
// not connect here; the first write opens the connection.
// timeout limits every PublishOrderCreated call.
func NewPublisher(brokers []string, timeout time.Duration) *Publisher {
	return &Publisher{
		writer: &kafka.Writer{
			Addr:  kafka.TCP(brokers...),
			Topic: events.TopicOrderCreated,
			// The default is round-robin, which would break the contract
			// "same key, same partition". Murmur2 is the hash the Java client
			// uses (decision D1), so Java tools with the same key agree with us.
			Balancer: &kafka.Murmur2Balancer{},
			// The default RequireNone reports success without waiting for the
			// broker. RequireAll waits until the broker has stored the message.
			RequiredAcks: kafka.RequireAll,
			// The default waits for 100 messages or BatchTimeout (1s) before
			// sending. We send one event per request, so send it at once.
			BatchSize:    1,
			WriteTimeout: timeout,
		},
		timeout: timeout,
	}
}

// PublishOrderCreated sends the event of a saved order with key = order id.
// After a timeout the message may or may not have been written; the worker
// is idempotent, so a duplicate event later does no harm.
func (p *Publisher) PublishOrderCreated(ctx context.Context, o order.Order) error {
	ctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()

	value, err := events.NewOrderCreated(o).Encode()
	if err != nil {
		return fmt.Errorf("encode orders.created %s: %w", o.ID, err)
	}
	if err := p.writer.WriteMessages(ctx, kafka.Message{Key: []byte(o.ID), Value: value}); err != nil {
		return fmt.Errorf("write orders.created %s: %w", o.ID, err)
	}
	return nil
}

// Close flushes pending writes and closes the connections.
func (p *Publisher) Close() error {
	return p.writer.Close()
}

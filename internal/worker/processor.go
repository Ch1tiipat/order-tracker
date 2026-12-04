// Package worker holds the rules of orders-worker: what to do with one
// orders.created message, and when its offset may be committed.
// It does not import Kafka, MongoDB or Redis; those come in as interfaces,
// so tests can use in-memory fakes.
package worker

import (
	"context"
	"log/slog"
	"time"

	"order-tracker/internal/events"
)

// Message is one Kafka message, reduced to what the worker needs.
type Message struct {
	Topic     string
	Partition int
	Offset    int64
	Key       []byte
	Value     []byte
}

// OrderStore is what the worker needs from MongoDB.
type OrderStore interface {
	// MarkProcessed changes pending to processed in one conditional update
	// and reports whether this call changed the order.
	MarkProcessed(ctx context.Context, id string, now time.Time) (bool, error)
	// Exists is only used to word the log line when MarkProcessed changed nothing.
	Exists(ctx context.Context, id string) (bool, error)
}

// CacheInvalidator removes the cached copy of an order (decision D3-A).
// It is declared here, where it is used, so httpapi.OrderCache stays as it is.
type CacheInvalidator interface {
	Delete(ctx context.Context, id string) error
}

// Outcome says what happened to a message. Every outcome except Retry
// means the message is finished and its offset may be committed.
type Outcome int

const (
	// Processed: this message changed the order from pending to processed.
	Processed Outcome = iota
	// AlreadyProcessed: the order was not pending any more (a duplicate event).
	AlreadyProcessed
	// NotFound: no order has this id.
	NotFound
	// NotPending: nothing changed, and checking whether the order exists failed.
	NotPending
	// Skipped: the message can never be processed (broken JSON, unknown
	// schemaVersion, bad id). Retrying would block the partition forever,
	// and there is no dead-letter queue yet, so it is logged and skipped.
	Skipped
	// Retry: a temporary failure (MongoDB down or slow). Do not commit;
	// handle the same message again.
	Retry
)

func (o Outcome) String() string {
	switch o {
	case Processed:
		return "processed"
	case AlreadyProcessed:
		return "already processed"
	case NotFound:
		return "not found"
	case NotPending:
		return "not pending"
	case Skipped:
		return "skipped"
	case Retry:
		return "retry"
	}
	return "unknown"
}

// ShouldCommit reports whether the offset may be committed after this outcome.
func (o Outcome) ShouldCommit() bool { return o != Retry }

// Processor handles one message at a time.
type Processor struct {
	store  OrderStore
	cache  CacheInvalidator // nil means the cache is off
	logger *slog.Logger
	now    func() time.Time
}

// NewProcessor creates a Processor. cache may be nil.
func NewProcessor(store OrderStore, cache CacheInvalidator, logger *slog.Logger, now func() time.Time) *Processor {
	return &Processor{store: store, cache: cache, logger: logger, now: now}
}

// Handle processes one orders.created message. The returned error is set
// only for Retry and says why.
func (p *Processor) Handle(ctx context.Context, msg Message) (Outcome, error) {
	log := p.logger.With("partition", msg.Partition, "offset", msg.Offset, "key", string(msg.Key))

	event, err := events.DecodeOrderCreated(msg.Value)
	if err != nil {
		log.Error("skipping message that cannot be processed", "error", err)
		return Skipped, nil
	}
	log = log.With("orderId", event.OrderID)

	changed, err := p.store.MarkProcessed(ctx, event.OrderID, p.now())
	if err != nil {
		return Retry, err
	}

	outcome := Processed
	if !changed {
		outcome = p.whyNotChanged(ctx, event.OrderID, log)
	}

	// Delete the cached copy even when nothing changed: it is harmless, and it
	// clears a key left behind if an earlier Delete of this order failed.
	p.invalidate(ctx, event.OrderID, log)

	if outcome == Processed {
		log.Info("order processed")
	} else {
		log.Info("order not changed", "outcome", outcome.String())
	}
	return outcome, nil
}

// whyNotChanged only chooses the outcome for the log. MarkProcessed has
// already made the decision; this read does not change anything.
func (p *Processor) whyNotChanged(ctx context.Context, id string, log *slog.Logger) Outcome {
	exists, err := p.store.Exists(ctx, id)
	switch {
	case err != nil:
		log.Warn("could not check whether order exists", "error", err)
		return NotPending
	case exists:
		return AlreadyProcessed
	default:
		return NotFound
	}
}

// invalidate deletes order:v1:<id>. A failure is only logged: the cache is
// optional, and the key expires after CACHE_TTL anyway (decision D3).
func (p *Processor) invalidate(ctx context.Context, id string, log *slog.Logger) {
	if p.cache == nil {
		return
	}
	if err := p.cache.Delete(ctx, id); err != nil {
		log.Warn("cache delete failed, old value may stay until CACHE_TTL", "error", err)
	}
}

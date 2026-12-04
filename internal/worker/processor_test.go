package worker

import (
	"context"
	"errors"
	"testing"
	"time"
)

const orderID = "6743a1f0c2b9e4a1d0f3b2c1"

func eventMessage(offset int64, value string) Message {
	return Message{Topic: "orders.created", Partition: 0, Offset: offset, Key: []byte(orderID), Value: []byte(value)}
}

const validEvent = `{"schemaVersion":1,"orderId":"` + orderID + `","totalSatang":70000,"createdAt":"2026-11-29T04:15:00.123Z"}`

func TestHandleSameEventTwiceChangesOrderOnce(t *testing.T) {
	store, cache := newFakeStore(), &fakeCache{}
	store.status[orderID] = "pending"
	p := NewProcessor(store, cache, quietLogger(), func() time.Time { return fixedNow })

	first, err := p.Handle(context.Background(), eventMessage(0, validEvent))
	if first != Processed || err != nil {
		t.Fatalf("first Handle = %v, %v; want processed, nil", first, err)
	}
	second, err := p.Handle(context.Background(), eventMessage(1, validEvent))
	if second != AlreadyProcessed || err != nil {
		t.Fatalf("second Handle = %v, %v; want already processed, nil", second, err)
	}

	if store.changes != 1 {
		t.Errorf("order changed %d times, want 1", store.changes)
	}
	if store.status[orderID] != "processed" {
		t.Errorf("status = %q, want processed", store.status[orderID])
	}
	// Delete runs both times: it is harmless and clears a key a failed
	// earlier Delete may have left.
	if len(cache.deleted) != 2 || cache.deleted[0] != orderID {
		t.Errorf("deleted = %q, want [%s %s]", cache.deleted, orderID, orderID)
	}
	if !first.ShouldCommit() || !second.ShouldCommit() {
		t.Error("both outcomes must allow the commit")
	}
}

func TestHandleUnknownOrderIsNotFound(t *testing.T) {
	store := newFakeStore()
	p := NewProcessor(store, nil, quietLogger(), func() time.Time { return fixedNow })

	outcome, err := p.Handle(context.Background(), eventMessage(0, validEvent))
	if outcome != NotFound || err != nil {
		t.Errorf("Handle = %v, %v; want not found, nil", outcome, err)
	}
}

func TestHandleSkipsMessagesThatCanNeverWork(t *testing.T) {
	tests := map[string]string{
		"broken json":    `{"schemaVersion":1,`,
		"schema version": `{"schemaVersion":2,"orderId":"` + orderID + `"}`,
		"bad order id":   `{"schemaVersion":1,"orderId":"not-an-id"}`,
	}
	for name, value := range tests {
		t.Run(name, func(t *testing.T) {
			store, cache := newFakeStore(), &fakeCache{}
			p := NewProcessor(store, cache, quietLogger(), func() time.Time { return fixedNow })

			outcome, err := p.Handle(context.Background(), eventMessage(0, value))
			if outcome != Skipped || err != nil {
				t.Fatalf("Handle = %v, %v; want skipped, nil", outcome, err)
			}
			if !outcome.ShouldCommit() {
				t.Error("a skipped message must be committed, or it blocks the partition")
			}
			if store.markCalls != 0 || len(cache.deleted) != 0 {
				t.Errorf("store calls=%d deletes=%d, want 0 and 0", store.markCalls, len(cache.deleted))
			}
		})
	}
}

func TestHandleStoreErrorAsksForRetry(t *testing.T) {
	store, cache := newFakeStore(), &fakeCache{}
	store.status[orderID] = "pending"
	store.markErr = errMongoDown
	p := NewProcessor(store, cache, quietLogger(), func() time.Time { return fixedNow })

	outcome, err := p.Handle(context.Background(), eventMessage(0, validEvent))
	if outcome != Retry || !errors.Is(err, errMongoDown) {
		t.Fatalf("Handle = %v, %v; want retry with the store error", outcome, err)
	}
	if outcome.ShouldCommit() {
		t.Error("Retry must not allow the commit")
	}
	if len(cache.deleted) != 0 {
		t.Errorf("deleted = %q, want nothing: the order did not change", cache.deleted)
	}
}

func TestHandleCacheDeleteErrorStillFinishes(t *testing.T) {
	store, cache := newFakeStore(), &fakeCache{err: errors.New("redis: connection refused")}
	store.status[orderID] = "pending"
	p := NewProcessor(store, cache, quietLogger(), func() time.Time { return fixedNow })

	outcome, err := p.Handle(context.Background(), eventMessage(0, validEvent))
	if outcome != Processed || err != nil {
		t.Errorf("Handle = %v, %v; want processed, nil (decision D3: rely on CACHE_TTL)", outcome, err)
	}
}

func TestHandleExistsErrorIsNotPending(t *testing.T) {
	store := newFakeStore()
	store.status[orderID] = "processed"
	store.existsErr = errMongoDown
	p := NewProcessor(store, nil, quietLogger(), func() time.Time { return fixedNow })

	outcome, err := p.Handle(context.Background(), eventMessage(0, validEvent))
	if outcome != NotPending || err != nil {
		t.Errorf("Handle = %v, %v; want not pending, nil", outcome, err)
	}
}

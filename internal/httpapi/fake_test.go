package httpapi

import (
	"context"
	"fmt"
	"sync"

	"order-tracker/internal/order"
)

// fakeRepo is an in-memory Repository and Pinger for handler tests.
// Set err to make every call fail, like a database that is down.
type fakeRepo struct {
	mu       sync.Mutex
	orders   map[string]order.Order
	nextID   int
	err      error
	getCalls int // how many times Get ran, to prove a cache HIT skips the database
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{orders: map[string]order.Order{}}
}

func (f *fakeRepo) Create(_ context.Context, o order.Order) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return "", f.err
	}
	f.nextID++
	o.ID = fmt.Sprintf("%024x", f.nextID) // 24 hex characters, like an ObjectId
	f.orders[o.ID] = o
	return o.ID, nil
}

func (f *fakeRepo) Get(_ context.Context, id string) (order.Order, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.getCalls++
	if f.err != nil {
		return order.Order{}, f.err
	}
	o, ok := f.orders[id]
	if !ok {
		return order.Order{}, order.ErrNotFound
	}
	return o, nil
}

func (f *fakeRepo) Ping(_ context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.err
}

// fakePublisher records every PublishOrderCreated call.
// Set err to act like Kafka being down.
type fakePublisher struct {
	mu        sync.Mutex
	published []order.Order
	ctxErrs   []error // ctx.Err() seen at each call, to check cancellation
	err       error
}

func (f *fakePublisher) PublishOrderCreated(ctx context.Context, o order.Order) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.published = append(f.published, o)
	f.ctxErrs = append(f.ctxErrs, ctx.Err())
	return f.err
}

// fakeCache is an in-memory OrderCache for handler tests.
// Set getErr to act like Redis being down for reads, setErr for writes.
type fakeCache struct {
	mu       sync.Mutex
	orders   map[string]order.Order
	getErr   error
	setErr   error
	setCalls int
}

func newFakeCache() *fakeCache {
	return &fakeCache{orders: map[string]order.Order{}}
}

func (f *fakeCache) Get(_ context.Context, id string) (order.Order, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.getErr != nil {
		return order.Order{}, false, f.getErr
	}
	o, ok := f.orders[id]
	return o, ok, nil
}

func (f *fakeCache) Set(_ context.Context, o order.Order) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.setCalls++
	if f.setErr != nil {
		return f.setErr
	}
	f.orders[o.ID] = o
	return nil
}

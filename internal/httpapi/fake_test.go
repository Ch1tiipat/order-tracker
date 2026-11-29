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
	mu     sync.Mutex
	orders map[string]order.Order
	nextID int
	err    error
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

package worker

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"time"
)

func quietLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

var fixedNow = time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)

// fakeStore keeps order statuses in a map and behaves like the conditional
// update: only a "pending" order changes.
type fakeStore struct {
	mu        sync.Mutex
	status    map[string]string
	changes   int   // how many times an order really changed
	markErr   error // makes MarkProcessed fail, like MongoDB being down
	existsErr error
	markCalls int
}

func newFakeStore() *fakeStore {
	return &fakeStore{status: map[string]string{}}
}

func (f *fakeStore) MarkProcessed(_ context.Context, id string, _ time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.markCalls++
	if f.markErr != nil {
		return false, f.markErr
	}
	if f.status[id] != "pending" {
		return false, nil
	}
	f.status[id] = "processed"
	f.changes++
	return true, nil
}

func (f *fakeStore) Exists(_ context.Context, id string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.existsErr != nil {
		return false, f.existsErr
	}
	_, ok := f.status[id]
	return ok, nil
}

// fakeCache records Delete calls.
type fakeCache struct {
	mu      sync.Mutex
	deleted []string
	err     error
}

func (f *fakeCache) Delete(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleted = append(f.deleted, id)
	return f.err
}

// fakeReader hands out a fixed list of messages and records commits.
// When the list is used up it blocks until ctx is cancelled, like a real
// reader waiting for new messages.
type fakeReader struct {
	mu        sync.Mutex
	messages  []Message
	next      int
	fetches   int
	committed []int64 // offsets
	commitErr error
	// onEmpty is called once when there is nothing left to fetch, so a
	// test can stop the loop at that point.
	onEmpty func()
}

func (f *fakeReader) FetchMessage(ctx context.Context) (Message, error) {
	f.mu.Lock()
	f.fetches++
	if f.next < len(f.messages) {
		m := f.messages[f.next]
		f.next++
		f.mu.Unlock()
		return m, nil
	}
	onEmpty := f.onEmpty
	f.onEmpty = nil
	f.mu.Unlock()
	if onEmpty != nil {
		onEmpty()
	}
	<-ctx.Done()
	return Message{}, ctx.Err()
}

func (f *fakeReader) CommitMessage(_ context.Context, m Message) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.commitErr != nil {
		return f.commitErr
	}
	f.committed = append(f.committed, m.Offset)
	return nil
}

var errMongoDown = errors.New("mongo: server selection timeout")

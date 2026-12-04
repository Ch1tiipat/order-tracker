package worker

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// runLoop runs the loop until the reader has nothing left (or ctx ends),
// and fails the test if it does not stop in time.
func runLoop(t *testing.T, ctx context.Context, reader *fakeReader, store *fakeStore) {
	t.Helper()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if reader.onEmpty == nil {
		reader.onEmpty = cancel
	}
	p := NewProcessor(store, &fakeCache{}, quietLogger(), func() time.Time { return fixedNow })
	loop := NewLoop(reader, p, quietLogger(), time.Second, time.Millisecond, 4*time.Millisecond)

	done := make(chan error, 1)
	go func() { done <- loop.Run(ctx) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop")
	}
}

func TestLoopCommitsEveryFinishedMessage(t *testing.T) {
	store := newFakeStore()
	store.status[orderID] = "pending"
	reader := &fakeReader{messages: []Message{
		eventMessage(0, validEvent),
		eventMessage(1, `not json`), // skipped, still committed
		eventMessage(2, validEvent), // duplicate, still committed
	}}

	runLoop(t, context.Background(), reader, store)

	if want := []int64{0, 1, 2}; !equalOffsets(reader.committed, want) {
		t.Errorf("committed offsets = %v, want %v", reader.committed, want)
	}
	if store.changes != 1 {
		t.Errorf("order changed %d times, want 1", store.changes)
	}
}

func TestLoopRetriesSameMessageWithoutCommittingOrFetching(t *testing.T) {
	store := newFakeStore()
	store.status[orderID] = "pending"
	store.markErr = errMongoDown
	reader := &fakeReader{messages: []Message{eventMessage(0, validEvent), eventMessage(1, validEvent)}}

	ctx, cancel := context.WithCancel(context.Background())
	// Stop the loop once it has retried a few times.
	go func() {
		for {
			store.mu.Lock()
			calls := store.markCalls
			store.mu.Unlock()
			if calls >= 3 {
				cancel()
				return
			}
			time.Sleep(time.Millisecond)
		}
	}()
	runLoop(t, ctx, reader, store)

	if len(reader.committed) != 0 {
		t.Errorf("committed %v, want nothing while the message keeps failing", reader.committed)
	}
	if reader.fetches != 1 {
		t.Errorf("fetches = %d, want 1: the loop must not move on to the next message", reader.fetches)
	}
}

func TestLoopCommitsAfterTemporaryErrorClears(t *testing.T) {
	store := newFakeStore()
	store.status[orderID] = "pending"
	store.markErr = errMongoDown
	reader := &fakeReader{messages: []Message{eventMessage(7, validEvent)}}

	// MongoDB "comes back" after the second failed call.
	go func() {
		for {
			store.mu.Lock()
			if store.markCalls >= 2 {
				store.markErr = nil
				store.mu.Unlock()
				return
			}
			store.mu.Unlock()
			time.Sleep(time.Millisecond)
		}
	}()
	runLoop(t, context.Background(), reader, store)

	if !equalOffsets(reader.committed, []int64{7}) {
		t.Errorf("committed %v, want [7]", reader.committed)
	}
	if store.status[orderID] != "processed" {
		t.Errorf("status = %q, want processed", store.status[orderID])
	}
}

func TestLoopCommitErrorDoesNotStopTheLoop(t *testing.T) {
	store := newFakeStore()
	store.status[orderID] = "pending"
	reader := &fakeReader{
		messages:  []Message{eventMessage(0, validEvent), eventMessage(1, validEvent)},
		commitErr: errors.New("kafka: coordinator not available"),
	}

	runLoop(t, context.Background(), reader, store)

	if reader.next != 2 {
		t.Errorf("handled %d messages, want 2 (decision D4-A: log and go on)", reader.next)
	}
}

func TestLoopStopsWhenContextIsCancelled(t *testing.T) {
	reader := &fakeReader{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	runLoop(t, ctx, reader, newFakeStore())

	if len(reader.committed) != 0 {
		t.Errorf("committed %v, want nothing", reader.committed)
	}
}

func TestHealthRoutes(t *testing.T) {
	tests := []struct {
		path    string
		pingErr error
		want    int
	}{
		{"/healthz", errMongoDown, http.StatusOK}, // liveness never checks MongoDB
		{"/readyz", nil, http.StatusOK},
		{"/readyz", errMongoDown, http.StatusServiceUnavailable},
	}
	for _, tt := range tests {
		rec := httptest.NewRecorder()
		HealthRoutes(pingFunc(func(context.Context) error { return tt.pingErr }), quietLogger()).
			ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tt.path, nil))
		if rec.Code != tt.want {
			t.Errorf("GET %s with ping error %v: status %d, want %d", tt.path, tt.pingErr, rec.Code, tt.want)
		}
	}
}

type pingFunc func(context.Context) error

func (f pingFunc) Ping(ctx context.Context) error { return f(ctx) }

func equalOffsets(got, want []int64) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

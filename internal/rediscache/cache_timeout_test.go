package rediscache

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"
)

// This test needs no Redis. It points the client at a port where nothing
// listens and checks two things: creating the client does not fail (it
// connects lazily), and Get gives up after the Cache timeout with an error
// instead of waiting for the go-redis default timeouts (5s per dial attempt).
func TestGetStopsAtCacheTimeoutWhenRedisIsDown(t *testing.T) {
	const timeout = 300 * time.Millisecond
	client := NewClient("127.0.0.1:1", "", timeout)
	t.Cleanup(func() { _ = client.Close() })
	cache := New(client, slog.New(slog.NewTextHandler(io.Discard, nil)), DefaultKeyPrefix, time.Minute, timeout)

	start := time.Now()
	_, found, err := cache.Get(context.Background(), "6743a1f0c2b9e4a1d0f3b2c1")
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("Get returned nil error, want an error: nothing listens on port 1")
	}
	if found {
		t.Error("found = true, want false")
	}
	if elapsed > 3*time.Second {
		t.Errorf("Get took %v, want about %v: the timeout was not applied", elapsed, timeout)
	}
	t.Logf("Get failed after %v: %v", elapsed, err)
}

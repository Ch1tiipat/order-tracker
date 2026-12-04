package rediscache

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"io"
	"log/slog"
	"os"
	"reflect"
	"testing"
	"time"

	"order-tracker/internal/order"
)

// newTestCache connects to the Redis in REDIS_TEST_ADDR (password from
// REDIS_TEST_PASSWORD, may be empty). Each test gets its own random key
// prefix, and its keys are deleted when the test ends, so tests never share
// keys and never touch the real "order:v1:" keys. Without REDIS_TEST_ADDR
// the test is skipped, so `go test ./...` works on a machine with no Redis.
func newTestCache(t *testing.T, ttl time.Duration) (*Cache, string) {
	t.Helper()
	addr := os.Getenv("REDIS_TEST_ADDR")
	if addr == "" {
		t.Skip("REDIS_TEST_ADDR is not set; skipping Redis integration test")
	}

	client := NewClient(addr, os.Getenv("REDIS_TEST_PASSWORD"), 2*time.Second)
	suffix := make([]byte, 6)
	if _, err := rand.Read(suffix); err != nil {
		t.Fatalf("random suffix: %v", err)
	}
	prefix := "test:" + hex.EncodeToString(suffix) + ":"

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		// SCAN walks the keys in small steps; KEYS would block Redis on a big database.
		var keys []string
		iter := client.Scan(ctx, 0, prefix+"*", 100).Iterator()
		for iter.Next(ctx) {
			keys = append(keys, iter.Val())
		}
		err := iter.Err()
		if err == nil && len(keys) > 0 {
			err = client.Del(ctx, keys...).Err()
		}
		if err != nil {
			t.Errorf("delete test keys %s*: %v", prefix, err)
		}
		_ = client.Close()
	})

	if err := client.Ping(context.Background()).Err(); err != nil {
		t.Fatalf("ping Redis (check REDIS_TEST_ADDR, REDIS_TEST_PASSWORD and that the container runs): %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return New(client, logger, prefix, ttl, 2*time.Second), prefix
}

func sampleOrder(t *testing.T) order.Order {
	t.Helper()
	o, err := order.New([]order.Item{{SKU: "BOOK-001", Qty: 2, UnitPriceSatang: 35_000}}, time.Now())
	if err != nil {
		t.Fatalf("order.New: %v", err)
	}
	o.ID = "6743a1f0c2b9e4a1d0f3b2c1"
	// The cache stores times as JSON text, which keeps nanoseconds but not
	// Go's monotonic clock reading, so compare against a UTC copy.
	o.CreatedAt = o.CreatedAt.UTC()
	o.UpdatedAt = o.UpdatedAt.UTC()
	return o
}

func TestSetThenGetReturnsSameOrderWithTTL(t *testing.T) {
	cache, prefix := newTestCache(t, time.Minute)
	ctx := context.Background()
	want := sampleOrder(t)

	if err := cache.Set(ctx, want); err != nil {
		t.Fatalf("Set: %v", err)
	}
	got, found, err := cache.Get(ctx, want.ID)
	if err != nil || !found {
		t.Fatalf("Get: found=%v err=%v, want found and no error", found, err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Get =\n%+v\nwant\n%+v", got, want)
	}

	ttl, err := cache.client.TTL(ctx, prefix+want.ID).Result()
	if err != nil {
		t.Fatalf("TTL: %v", err)
	}
	if ttl <= 0 || ttl > time.Minute {
		t.Errorf("TTL = %v, want between 0 and 1m", ttl)
	}
}

func TestGetMissingKeyIsNotFound(t *testing.T) {
	cache, _ := newTestCache(t, time.Minute)

	_, found, err := cache.Get(context.Background(), "ffffffffffffffffffffffff")
	if err != nil || found {
		t.Fatalf("Get: found=%v err=%v, want not found and no error", found, err)
	}
}

func TestMalformedValueIsNotFoundAndSetOverwritesIt(t *testing.T) {
	cache, prefix := newTestCache(t, time.Minute)
	ctx := context.Background()
	o := sampleOrder(t)

	if err := cache.client.Set(ctx, prefix+o.ID, "not-json", time.Minute).Err(); err != nil {
		t.Fatalf("write malformed value: %v", err)
	}
	_, found, err := cache.Get(ctx, o.ID)
	if err != nil || found {
		t.Fatalf("Get malformed: found=%v err=%v, want not found and no error", found, err)
	}

	if err := cache.Set(ctx, o); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if _, found, err := cache.Get(ctx, o.ID); err != nil || !found {
		t.Fatalf("Get after Set: found=%v err=%v, want found", found, err)
	}
}

func TestKeyExpiresAfterTTL(t *testing.T) {
	cache, _ := newTestCache(t, time.Second)
	ctx := context.Background()
	o := sampleOrder(t)

	if err := cache.Set(ctx, o); err != nil {
		t.Fatalf("Set: %v", err)
	}
	time.Sleep(1500 * time.Millisecond)
	if _, found, err := cache.Get(ctx, o.ID); err != nil || found {
		t.Fatalf("Get after TTL: found=%v err=%v, want not found", found, err)
	}
}

func TestDeleteRemovesKey(t *testing.T) {
	cache, prefix := newTestCache(t, time.Minute)
	ctx := context.Background()
	o := sampleOrder(t)

	if err := cache.Set(ctx, o); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if err := cache.Delete(ctx, o.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	n, err := cache.client.Exists(ctx, prefix+o.ID).Result()
	if err != nil {
		t.Fatalf("Exists: %v", err)
	}
	if n != 0 {
		t.Errorf("key %s still exists after Delete", prefix+o.ID)
	}
}

func TestDeleteMissingKeyIsNotAnError(t *testing.T) {
	cache, _ := newTestCache(t, time.Minute)

	if err := cache.Delete(context.Background(), "ffffffffffffffffffffffff"); err != nil {
		t.Errorf("Delete of a missing key: %v, want nil", err)
	}
}

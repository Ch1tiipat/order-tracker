// Package rediscache keeps copies of orders in Redis for a short time.
// It implements the httpapi.OrderCache interface. MongoDB stays the source
// of truth: anything here may be missing, expired or (until the TTL ends) old.
package rediscache

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/redis/go-redis/v9"

	"order-tracker/internal/order"
)

// DefaultKeyPrefix is put before the order id to build a key, for example
// "order:v1:6743a1f0c2b9e4a1d0f3b2c1". "v1" is the version of the value
// format below: if the format changes, a new prefix stops old values from
// being read with the new format.
const DefaultKeyPrefix = "order:v1:"

// entry is the JSON stored as the value of one key.
// It is separate from the API response so the cache format and the API can
// change independently.
type entry struct {
	ID          string      `json:"id"`
	Items       []entryItem `json:"items"`
	TotalSatang int64       `json:"totalSatang"`
	Status      string      `json:"status"`
	CreatedAt   time.Time   `json:"createdAt"`
	UpdatedAt   time.Time   `json:"updatedAt"`
}

type entryItem struct {
	SKU             string `json:"sku"`
	Qty             int64  `json:"qty"`
	UnitPriceSatang int64  `json:"unitPriceSatang"`
}

// NewClient creates a go-redis client whose socket timeouts match timeout.
// The client does not connect here; it connects on the first command.
func NewClient(addr, password string, timeout time.Duration) *redis.Client {
	return redis.NewClient(&redis.Options{
		Addr:         addr,
		Password:     password,
		DialTimeout:  timeout,
		ReadTimeout:  timeout,
		WriteTimeout: timeout,
		// Without this the client ignores the deadline of the ctx we pass in.
		ContextTimeoutEnabled: true,
	})
}

// Cache reads and writes orders in Redis.
type Cache struct {
	client  *redis.Client
	logger  *slog.Logger
	prefix  string
	ttl     time.Duration
	timeout time.Duration
}

// New creates a Cache. Keys are prefix + order id and expire after ttl.
// timeout limits every Redis call.
func New(client *redis.Client, logger *slog.Logger, prefix string, ttl, timeout time.Duration) *Cache {
	return &Cache{client: client, logger: logger, prefix: prefix, ttl: ttl, timeout: timeout}
}

// Get returns the cached order and true, or false when the key does not
// exist. A value that cannot be decoded is logged and reported as not found,
// so the caller reads MongoDB and Set then overwrites the bad value.
// An error means Redis itself failed (down, timeout, wrong password).
func (c *Cache) Get(ctx context.Context, id string) (order.Order, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	key := c.prefix + id
	raw, err := c.client.Get(ctx, key).Bytes()
	if errors.Is(err, redis.Nil) {
		return order.Order{}, false, nil
	}
	if err != nil {
		return order.Order{}, false, fmt.Errorf("redis get %s: %w", key, err)
	}

	var e entry
	if err := json.Unmarshal(raw, &e); err != nil || e.ID != id {
		c.logger.Warn("malformed cache value, treating as miss", "key", key, "error", err)
		return order.Order{}, false, nil
	}
	return fromEntry(e), true, nil
}

// Set stores o under its id for the cache TTL, replacing any old value.
func (c *Cache) Set(ctx context.Context, o order.Order) error {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	raw, err := json.Marshal(toEntry(o))
	if err != nil {
		return fmt.Errorf("encode order %s: %w", o.ID, err)
	}
	key := c.prefix + o.ID
	if err := c.client.Set(ctx, key, raw, c.ttl).Err(); err != nil {
		return fmt.Errorf("redis set %s: %w", key, err)
	}
	return nil
}

// Delete removes the cached copy of an order, so the next GET reads MongoDB.
// Deleting a key that does not exist is not an error.
func (c *Cache) Delete(ctx context.Context, id string) error {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	key := c.prefix + id
	if err := c.client.Del(ctx, key).Err(); err != nil {
		return fmt.Errorf("redis del %s: %w", key, err)
	}
	return nil
}

func toEntry(o order.Order) entry {
	items := make([]entryItem, len(o.Items))
	for i, it := range o.Items {
		items[i] = entryItem{SKU: it.SKU, Qty: it.Qty, UnitPriceSatang: it.UnitPriceSatang}
	}
	return entry{
		ID:          o.ID,
		Items:       items,
		TotalSatang: o.TotalSatang,
		Status:      o.Status,
		CreatedAt:   o.CreatedAt.UTC(),
		UpdatedAt:   o.UpdatedAt.UTC(),
	}
}

func fromEntry(e entry) order.Order {
	items := make([]order.Item, len(e.Items))
	for i, it := range e.Items {
		items[i] = order.Item{SKU: it.SKU, Qty: it.Qty, UnitPriceSatang: it.UnitPriceSatang}
	}
	return order.Order{
		ID:          e.ID,
		Items:       items,
		TotalSatang: e.TotalSatang,
		Status:      e.Status,
		CreatedAt:   e.CreatedAt.UTC(),
		UpdatedAt:   e.UpdatedAt.UTC(),
	}
}

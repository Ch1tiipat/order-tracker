// Package config reads all runtime settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Config holds every setting the orders-api needs at startup.
type Config struct {
	HTTPAddr        string
	MongoURI        string
	MongoDB         string
	DBTimeout       time.Duration
	ShutdownTimeout time.Duration

	// RedisAddr is host:port of Redis. Empty means the cache is off and
	// GET /orders/{id} always reads MongoDB (X-Cache: BYPASS).
	RedisAddr     string
	RedisPassword string
	// RedisTimeout limits every Redis call. It is much shorter than DBTimeout
	// because the cache is optional: when Redis is slow we give up and read MongoDB.
	RedisTimeout time.Duration
	// CacheTTL is how long a cached order lives in Redis.
	CacheTTL time.Duration

	// KafkaBrokers comes from KAFKA_BROKERS, a comma-separated list of
	// host:port. Empty means orders-api sends no events.
	KafkaBrokers []string
	// KafkaTimeout limits sending one event (orders-api) and committing one
	// offset (orders-worker).
	KafkaTimeout time.Duration
	// KafkaGroupID is the consumer group of orders-worker.
	KafkaGroupID string
	// WorkerHTTPAddr is where orders-worker serves /healthz and /readyz.
	WorkerHTTPAddr string
}

// Load builds a Config from environment variables.
// getenv is passed in (usually os.Getenv) so tests can supply fake values.
func Load(getenv func(string) string) (Config, error) {
	cfg := Config{
		HTTPAddr: valueOrDefault(getenv("HTTP_ADDR"), ":8080"),
		MongoURI: getenv("MONGO_URI"),
		MongoDB:  valueOrDefault(getenv("MONGO_DB"), "orders"),

		RedisAddr:     getenv("REDIS_ADDR"),
		RedisPassword: getenv("REDIS_PASSWORD"),

		KafkaBrokers:   splitList(getenv("KAFKA_BROKERS")),
		KafkaGroupID:   valueOrDefault(getenv("KAFKA_GROUP_ID"), "orders-worker"),
		WorkerHTTPAddr: valueOrDefault(getenv("WORKER_HTTP_ADDR"), ":8081"),
	}
	if cfg.MongoURI == "" {
		return Config{}, errors.New("MONGO_URI is required")
	}

	var err error
	if cfg.DBTimeout, err = parsePositiveDuration("DB_TIMEOUT", getenv("DB_TIMEOUT"), 3*time.Second); err != nil {
		return Config{}, err
	}
	if cfg.ShutdownTimeout, err = parsePositiveDuration("SHUTDOWN_TIMEOUT", getenv("SHUTDOWN_TIMEOUT"), 10*time.Second); err != nil {
		return Config{}, err
	}
	// Defaults chosen by the owner, not measured: 200ms and 30s.
	if cfg.RedisTimeout, err = parsePositiveDuration("REDIS_TIMEOUT", getenv("REDIS_TIMEOUT"), 200*time.Millisecond); err != nil {
		return Config{}, err
	}
	if cfg.CacheTTL, err = parsePositiveDuration("CACHE_TTL", getenv("CACHE_TTL"), 30*time.Second); err != nil {
		return Config{}, err
	}
	// Proposed in the step 4 plan and accepted by the owner, not measured: 2s. It must stay below the HTTP
	// server's WriteTimeout (10s) because POST waits for the send.
	if cfg.KafkaTimeout, err = parsePositiveDuration("KAFKA_TIMEOUT", getenv("KAFKA_TIMEOUT"), 2*time.Second); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// splitList turns "a:1, b:2" into ["a:1", "b:2"] and skips empty parts,
// so an empty value gives an empty (nil) list.
func splitList(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func valueOrDefault(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

// parsePositiveDuration accepts Go duration text such as "3s" or "500ms".
func parsePositiveDuration(name, raw string, fallback time.Duration) (time.Duration, error) {
	if raw == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", name, err)
	}
	if d <= 0 {
		return 0, fmt.Errorf("%s: must be greater than zero, got %s", name, raw)
	}
	return d, nil
}

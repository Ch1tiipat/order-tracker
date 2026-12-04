package config

import (
	"testing"
	"time"
)

// fakeEnv turns a map into a getenv function.
func fakeEnv(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func TestLoadUsesDefaults(t *testing.T) {
	cfg, err := Load(fakeEnv(map[string]string{"MONGO_URI": "mongodb://example"}))
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}
	if cfg.HTTPAddr != ":8080" {
		t.Errorf("HTTPAddr = %q, want %q", cfg.HTTPAddr, ":8080")
	}
	if cfg.MongoDB != "orders" {
		t.Errorf("MongoDB = %q, want %q", cfg.MongoDB, "orders")
	}
	if cfg.DBTimeout != 3*time.Second {
		t.Errorf("DBTimeout = %v, want 3s", cfg.DBTimeout)
	}
	if cfg.ShutdownTimeout != 10*time.Second {
		t.Errorf("ShutdownTimeout = %v, want 10s", cfg.ShutdownTimeout)
	}
	if cfg.RedisAddr != "" {
		t.Errorf("RedisAddr = %q, want empty (cache off)", cfg.RedisAddr)
	}
	if cfg.RedisTimeout != 200*time.Millisecond {
		t.Errorf("RedisTimeout = %v, want 200ms", cfg.RedisTimeout)
	}
	if cfg.CacheTTL != 30*time.Second {
		t.Errorf("CacheTTL = %v, want 30s", cfg.CacheTTL)
	}
	if len(cfg.KafkaBrokers) != 0 {
		t.Errorf("KafkaBrokers = %q, want empty (events off)", cfg.KafkaBrokers)
	}
	if cfg.KafkaTimeout != 2*time.Second {
		t.Errorf("KafkaTimeout = %v, want 2s", cfg.KafkaTimeout)
	}
	if cfg.KafkaGroupID != "orders-worker" || cfg.WorkerHTTPAddr != ":8081" {
		t.Errorf("KafkaGroupID=%q WorkerHTTPAddr=%q, want orders-worker and :8081", cfg.KafkaGroupID, cfg.WorkerHTTPAddr)
	}
}

func TestLoadSplitsKafkaBrokers(t *testing.T) {
	cfg, err := Load(fakeEnv(map[string]string{
		"MONGO_URI":     "mongodb://example",
		"KAFKA_BROKERS": " kafka:19092, ,other:9092 ",
		"KAFKA_TIMEOUT": "500ms",
	}))
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}
	want := []string{"kafka:19092", "other:9092"}
	if len(cfg.KafkaBrokers) != len(want) || cfg.KafkaBrokers[0] != want[0] || cfg.KafkaBrokers[1] != want[1] {
		t.Errorf("KafkaBrokers = %q, want %q", cfg.KafkaBrokers, want)
	}
	if cfg.KafkaTimeout != 500*time.Millisecond {
		t.Errorf("KafkaTimeout = %v, want 500ms", cfg.KafkaTimeout)
	}
}

func TestLoadReadsValues(t *testing.T) {
	cfg, err := Load(fakeEnv(map[string]string{
		"MONGO_URI":        "mongodb://example",
		"MONGO_DB":         "shop",
		"HTTP_ADDR":        "127.0.0.1:9000",
		"DB_TIMEOUT":       "500ms",
		"SHUTDOWN_TIMEOUT": "2s",
		"REDIS_ADDR":       "127.0.0.1:6379",
		"REDIS_PASSWORD":   "example",
		"REDIS_TIMEOUT":    "100ms",
		"CACHE_TTL":        "1m",
	}))
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}
	if cfg.MongoDB != "shop" || cfg.HTTPAddr != "127.0.0.1:9000" {
		t.Errorf("got MongoDB=%q HTTPAddr=%q", cfg.MongoDB, cfg.HTTPAddr)
	}
	if cfg.DBTimeout != 500*time.Millisecond || cfg.ShutdownTimeout != 2*time.Second {
		t.Errorf("got DBTimeout=%v ShutdownTimeout=%v", cfg.DBTimeout, cfg.ShutdownTimeout)
	}
	if cfg.RedisAddr != "127.0.0.1:6379" || cfg.RedisPassword != "example" {
		t.Errorf("got RedisAddr=%q, RedisPassword set=%v", cfg.RedisAddr, cfg.RedisPassword != "")
	}
	if cfg.RedisTimeout != 100*time.Millisecond || cfg.CacheTTL != time.Minute {
		t.Errorf("got RedisTimeout=%v CacheTTL=%v", cfg.RedisTimeout, cfg.CacheTTL)
	}
}

func TestLoadRejectsBadValues(t *testing.T) {
	tests := map[string]map[string]string{
		"missing MONGO_URI":  {},
		"unparsable timeout": {"MONGO_URI": "mongodb://example", "DB_TIMEOUT": "three seconds"},
		"zero timeout":       {"MONGO_URI": "mongodb://example", "DB_TIMEOUT": "0s"},
		"negative shutdown":  {"MONGO_URI": "mongodb://example", "SHUTDOWN_TIMEOUT": "-1s"},
		"zero cache TTL":     {"MONGO_URI": "mongodb://example", "CACHE_TTL": "0s"},
		"bad redis timeout":  {"MONGO_URI": "mongodb://example", "REDIS_TIMEOUT": "fast"},
		"zero kafka timeout": {"MONGO_URI": "mongodb://example", "KAFKA_TIMEOUT": "0s"},
	}
	for name, env := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(fakeEnv(env)); err == nil {
				t.Fatal("Load returned nil error, want an error")
			}
		})
	}
}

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
}

func TestLoadReadsValues(t *testing.T) {
	cfg, err := Load(fakeEnv(map[string]string{
		"MONGO_URI":        "mongodb://example",
		"MONGO_DB":         "shop",
		"HTTP_ADDR":        "127.0.0.1:9000",
		"DB_TIMEOUT":       "500ms",
		"SHUTDOWN_TIMEOUT": "2s",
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
}

func TestLoadRejectsBadValues(t *testing.T) {
	tests := map[string]map[string]string{
		"missing MONGO_URI":  {},
		"unparsable timeout": {"MONGO_URI": "mongodb://example", "DB_TIMEOUT": "three seconds"},
		"zero timeout":       {"MONGO_URI": "mongodb://example", "DB_TIMEOUT": "0s"},
		"negative shutdown":  {"MONGO_URI": "mongodb://example", "SHUTDOWN_TIMEOUT": "-1s"},
	}
	for name, env := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(fakeEnv(env)); err == nil {
				t.Fatal("Load returned nil error, want an error")
			}
		})
	}
}

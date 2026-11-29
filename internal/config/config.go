// Package config reads all runtime settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"time"
)

// Config holds every setting the orders-api needs at startup.
type Config struct {
	HTTPAddr        string
	MongoURI        string
	MongoDB         string
	DBTimeout       time.Duration
	ShutdownTimeout time.Duration
}

// Load builds a Config from environment variables.
// getenv is passed in (usually os.Getenv) so tests can supply fake values.
func Load(getenv func(string) string) (Config, error) {
	cfg := Config{
		HTTPAddr: valueOrDefault(getenv("HTTP_ADDR"), ":8080"),
		MongoURI: getenv("MONGO_URI"),
		MongoDB:  valueOrDefault(getenv("MONGO_DB"), "orders"),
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
	return cfg, nil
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

// Command orders-api runs the Order Tracker REST API.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/redis/go-redis/v9"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"order-tracker/internal/config"
	"order-tracker/internal/httpapi"
	"order-tracker/internal/kafkabus"
	"order-tracker/internal/mongorepo"
	"order-tracker/internal/rediscache"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		logger.Error("orders-api stopped with error", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}

	// ctx is cancelled when the process gets Ctrl+C (os.Interrupt) or SIGTERM.
	// Kubernetes and Docker send SIGTERM when they stop a container.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Connect does not wait for MongoDB to answer. If MongoDB is down the API
	// still starts, and /readyz reports 503 until the database is reachable.
	client, err := mongo.Connect(options.Client().ApplyURI(cfg.MongoURI))
	if err != nil {
		return err
	}
	repo := mongorepo.New(client, cfg.MongoDB, cfg.DBTimeout)

	// The cache is optional. The interface variable stays nil when REDIS_ADDR
	// is empty, so the handler answers every GET from MongoDB (X-Cache: BYPASS).
	// NewClient does not connect either: if Redis is down the API still starts.
	var cache httpapi.OrderCache
	var redisClient *redis.Client
	if cfg.RedisAddr != "" {
		redisClient = rediscache.NewClient(cfg.RedisAddr, cfg.RedisPassword, cfg.RedisTimeout)
		cache = rediscache.New(redisClient, logger, rediscache.DefaultKeyPrefix, cfg.CacheTTL, cfg.RedisTimeout)
		logger.Info("order cache enabled", "redisAddr", cfg.RedisAddr, "ttl", cfg.CacheTTL.String())
	} else {
		logger.Warn("REDIS_ADDR is empty, order cache disabled")
	}

	// Events are optional in the same way. With KAFKA_BROKERS empty the
	// publisher stays nil and POST /orders sends no event.
	var publisher httpapi.EventPublisher
	var kafkaPublisher *kafkabus.Publisher
	if len(cfg.KafkaBrokers) > 0 {
		kafkaPublisher = kafkabus.NewPublisher(cfg.KafkaBrokers, cfg.KafkaTimeout)
		publisher = kafkaPublisher
		logger.Info("order events enabled", "kafkaBrokers", cfg.KafkaBrokers, "timeout", cfg.KafkaTimeout.String())
	} else {
		logger.Warn("KAFKA_BROKERS is empty, order events disabled")
	}

	api := httpapi.New(repo, repo, cache, publisher, logger, time.Now)
	server := &http.Server{
		Addr:    cfg.HTTPAddr,
		Handler: api.Routes(),
		// Timeouts stop slow or stuck clients from holding connections forever.
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	serverErr := make(chan error, 1)
	go func() {
		logger.Info("orders-api listening", "addr", cfg.HTTPAddr)
		serverErr <- server.ListenAndServe()
	}()

	select {
	case err := <-serverErr:
		// The server stopped by itself, for example because the port is in use.
		closePublisher(kafkaPublisher, logger)
		closeRedis(redisClient)
		_ = client.Disconnect(context.Background())
		return err
	case <-ctx.Done():
		logger.Info("shutdown signal received")
	}

	// Graceful shutdown: stop accepting new connections and wait for
	// in-flight requests to finish, but never longer than ShutdownTimeout.
	// Kafka, Redis and MongoDB are closed last, because in-flight requests may still use them.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	shutdownErr := server.Shutdown(shutdownCtx)
	if err := <-serverErr; !errors.Is(err, http.ErrServerClosed) && shutdownErr == nil {
		shutdownErr = err
	}
	closePublisher(kafkaPublisher, logger)
	closeRedis(redisClient)
	if err := client.Disconnect(shutdownCtx); err != nil && shutdownErr == nil {
		shutdownErr = err
	}
	if shutdownErr != nil {
		return shutdownErr
	}
	logger.Info("orders-api stopped cleanly")
	return nil
}

// closePublisher flushes and closes the Kafka writer. Every send already
// waited for its result, so a close error is only logged.
func closePublisher(p *kafkabus.Publisher, logger *slog.Logger) {
	if p == nil {
		return
	}
	if err := p.Close(); err != nil {
		logger.Warn("close kafka publisher", "error", err)
	}
}

// closeRedis closes the Redis connection pool. A close error only means
// connections were already broken, so it does not fail the shutdown.
func closeRedis(c *redis.Client) {
	if c != nil {
		_ = c.Close()
	}
}

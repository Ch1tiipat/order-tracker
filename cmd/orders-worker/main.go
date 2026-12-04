// Command orders-worker reads orders.created events and changes each order
// from pending to processed, then drops the order's cached copy in Redis.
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
	"order-tracker/internal/kafkabus"
	"order-tracker/internal/mongorepo"
	"order-tracker/internal/rediscache"
	"order-tracker/internal/worker"
)

// Retry waits for a message that fails (MongoDB down): start at 200ms and
// double up to 5s. Chosen in the step 4 plan, not measured.
const (
	retryBackoffMin = 200 * time.Millisecond
	retryBackoffMax = 5 * time.Second
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		logger.Error("orders-worker stopped with error", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	// Unlike orders-api, Kafka is the whole job of the worker.
	if len(cfg.KafkaBrokers) == 0 {
		return errors.New("KAFKA_BROKERS is required for orders-worker")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	client, err := mongo.Connect(options.Client().ApplyURI(cfg.MongoURI))
	if err != nil {
		return err
	}
	repo := mongorepo.New(client, cfg.MongoDB, cfg.DBTimeout)

	// The cache is optional here too. The interface variable stays nil when
	// REDIS_ADDR is empty, and the worker then deletes nothing.
	var cache worker.CacheInvalidator
	var redisClient *redis.Client
	if cfg.RedisAddr != "" {
		redisClient = rediscache.NewClient(cfg.RedisAddr, cfg.RedisPassword, cfg.RedisTimeout)
		cache = rediscache.New(redisClient, logger, rediscache.DefaultKeyPrefix, cfg.CacheTTL, cfg.RedisTimeout)
	} else {
		logger.Warn("REDIS_ADDR is empty, cached orders will not be deleted")
	}

	consumer := kafkabus.NewConsumer(cfg.KafkaBrokers, cfg.KafkaGroupID, logger)
	processor := worker.NewProcessor(repo, cache, logger, time.Now)
	loop := worker.NewLoop(consumer, processor, logger, cfg.KafkaTimeout, retryBackoffMin, retryBackoffMax)

	healthServer := &http.Server{
		Addr:              cfg.WorkerHTTPAddr,
		Handler:           worker.HealthRoutes(repo, logger),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      5 * time.Second,
	}
	healthErr := make(chan error, 1)
	go func() {
		logger.Info("orders-worker health server listening", "addr", cfg.WorkerHTTPAddr)
		healthErr <- healthServer.ListenAndServe()
	}()

	logger.Info("orders-worker started", "kafkaBrokers", cfg.KafkaBrokers, "group", cfg.KafkaGroupID)
	loopErr := make(chan error, 1)
	go func() { loopErr <- loop.Run(ctx) }()

	// Wait for a stop signal, or for the health server to fail (port in use).
	var runErr error
	select {
	case <-ctx.Done():
		logger.Info("shutdown signal received")
	case err := <-healthErr:
		runErr = err
		stop() // also stop the loop
	}

	// Graceful shutdown, in order:
	// 1. The loop stops fetching. A message already started may finish and
	//    commit; one that is still failing is not committed and comes back
	//    after a restart.
	// 2. The reader closes. 3. The health server stops. 4. Redis, then MongoDB.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	select {
	case err := <-loopErr:
		if err != nil && runErr == nil {
			runErr = err
		}
	case <-shutdownCtx.Done():
		logger.Warn("loop did not stop within SHUTDOWN_TIMEOUT")
	}
	if err := consumer.Close(); err != nil {
		logger.Warn("close kafka consumer", "error", err)
	}
	if err := healthServer.Shutdown(shutdownCtx); err != nil && runErr == nil {
		runErr = err
	}
	if redisClient != nil {
		_ = redisClient.Close()
	}
	if err := client.Disconnect(shutdownCtx); err != nil && runErr == nil {
		runErr = err
	}
	if runErr != nil && !errors.Is(runErr, http.ErrServerClosed) {
		return runErr
	}
	logger.Info("orders-worker stopped cleanly")
	return nil
}

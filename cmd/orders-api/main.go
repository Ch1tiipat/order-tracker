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

	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"order-tracker/internal/config"
	"order-tracker/internal/httpapi"
	"order-tracker/internal/mongorepo"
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

	api := httpapi.New(repo, repo, logger, time.Now)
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
		_ = client.Disconnect(context.Background())
		return err
	case <-ctx.Done():
		logger.Info("shutdown signal received")
	}

	// Graceful shutdown: stop accepting new connections and wait for
	// in-flight requests to finish, but never longer than ShutdownTimeout.
	// MongoDB is closed last, because in-flight requests may still use it.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	shutdownErr := server.Shutdown(shutdownCtx)
	if err := <-serverErr; !errors.Is(err, http.ErrServerClosed) && shutdownErr == nil {
		shutdownErr = err
	}
	if err := client.Disconnect(shutdownCtx); err != nil && shutdownErr == nil {
		shutdownErr = err
	}
	if shutdownErr != nil {
		return shutdownErr
	}
	logger.Info("orders-api stopped cleanly")
	return nil
}

// Package httpapi holds the HTTP handlers of orders-api.
package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"order-tracker/internal/order"
)

// Repository is what the handlers need from storage. Handlers depend on this
// interface, not on MongoDB, so tests can pass an in-memory fake instead.
type Repository interface {
	// Create saves o and returns the new order id.
	Create(ctx context.Context, o order.Order) (string, error)
	// Get returns order.ErrNotFound when no order has this id.
	Get(ctx context.Context, id string) (order.Order, error)
}

// Pinger checks that the database answers. /readyz uses it.
type Pinger interface {
	Ping(ctx context.Context) error
}

// OrderCache keeps short-lived copies of orders for GET /orders/{id}.
// MongoDB (Repository) stays the source of truth.
type OrderCache interface {
	// Get returns found=false when the order is not cached. An error means
	// the cache itself failed; the handler then reads the Repository instead.
	Get(ctx context.Context, id string) (o order.Order, found bool, err error)
	// Set stores o until the cache TTL ends.
	Set(ctx context.Context, o order.Order) error
}

// EventPublisher sends the orders.created event after an order is saved.
type EventPublisher interface {
	// PublishOrderCreated sends the event of a saved order (o.ID is set).
	PublishOrderCreated(ctx context.Context, o order.Order) error
}

// API groups the dependencies the handlers share.
type API struct {
	repo      Repository
	pinger    Pinger
	cache     OrderCache     // nil means the cache is off
	publisher EventPublisher // nil means events are off
	logger    *slog.Logger
	now       func() time.Time
}

// New creates an API. cache and publisher may be nil to run without a
// cache or without Kafka. now is passed in so tests can control the clock.
func New(repo Repository, pinger Pinger, cache OrderCache, publisher EventPublisher, logger *slog.Logger, now func() time.Time) *API {
	return &API{repo: repo, pinger: pinger, cache: cache, publisher: publisher, logger: logger, now: now}
}

// Routes returns a router with every endpoint registered.
// Go 1.22+ ServeMux patterns include the method, for example "GET /healthz".
func (a *API) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", a.healthz)
	mux.HandleFunc("GET /readyz", a.readyz)
	mux.HandleFunc("POST /orders", a.createOrder)
	mux.HandleFunc("GET /orders/{id}", a.getOrder)
	return mux
}

// healthz reports that the process is alive. It never touches the database,
// so a database outage does not make Kubernetes restart a healthy process.
func (a *API) healthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// readyz reports whether the database answers, so traffic is only sent
// to an instance that can actually serve it. It does not check Redis: the
// API still answers from MongoDB when Redis is down (owner's decision F1).
// It does not check Kafka either: POST still answers 201 when Kafka is
// down (README policy 4, decision D5).
func (a *API) readyz(w http.ResponseWriter, r *http.Request) {
	if err := a.pinger.Ping(r.Context()); err != nil {
		a.logger.Warn("readiness check failed", "error", err)
		writeError(w, http.StatusServiceUnavailable, "not_ready", "database is not reachable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

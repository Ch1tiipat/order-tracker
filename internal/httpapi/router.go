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

// API groups the dependencies the handlers share.
type API struct {
	repo   Repository
	pinger Pinger
	logger *slog.Logger
	now    func() time.Time
}

// New creates an API. now is passed in so tests can control the clock.
func New(repo Repository, pinger Pinger, logger *slog.Logger, now func() time.Time) *API {
	return &API{repo: repo, pinger: pinger, logger: logger, now: now}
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
// to an instance that can actually serve it.
func (a *API) readyz(w http.ResponseWriter, r *http.Request) {
	if err := a.pinger.Ping(r.Context()); err != nil {
		a.logger.Warn("readiness check failed", "error", err)
		writeError(w, http.StatusServiceUnavailable, "not_ready", "database is not reachable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

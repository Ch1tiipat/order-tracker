// Package httpapi holds the HTTP handlers of orders-api.
package httpapi

import (
	"log/slog"
	"net/http"
)

// API groups the dependencies the handlers share.
type API struct {
	logger *slog.Logger
}

// New creates an API.
func New(logger *slog.Logger) *API {
	return &API{logger: logger}
}

// Routes returns a router with every endpoint registered.
// Go 1.22+ ServeMux patterns include the method, for example "GET /healthz".
func (a *API) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", a.healthz)
	return mux
}

// healthz reports that the process is alive. It never touches the database,
// so a database outage does not make Kubernetes restart a healthy process.
func (a *API) healthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

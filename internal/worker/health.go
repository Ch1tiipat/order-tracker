package worker

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
)

// Pinger checks that MongoDB answers.
type Pinger interface {
	Ping(ctx context.Context) error
}

// HealthRoutes returns the worker's small HTTP server for probes (decision
// D6-A). The worker image is distroless and has no shell, so Kubernetes
// in step 5 cannot run a command inside it; it needs HTTP endpoints.
//
//   - GET /healthz: the process is alive. It touches nothing else, the same
//     rule as orders-api.
//   - GET /readyz: MongoDB answers. Without MongoDB no message can be
//     finished. Kafka is not checked: the reader reconnects by itself.
func HealthRoutes(pinger Pinger, logger *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeStatus(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if err := pinger.Ping(r.Context()); err != nil {
			logger.Warn("readiness check failed", "error", err)
			writeStatus(w, http.StatusServiceUnavailable, map[string]any{
				"error": map[string]string{"code": "not_ready", "message": "database is not reachable"},
			})
			return
		}
		writeStatus(w, http.StatusOK, map[string]string{"status": "ready"})
	})
	return mux
}

func writeStatus(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

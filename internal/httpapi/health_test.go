package httpapi

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// quietLogger discards log output so test results stay readable.
func quietLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// fixedNow is the clock every handler test uses.
var fixedNow = time.Date(2026, 11, 29, 4, 15, 0, 123_000_000, time.UTC)

func newTestAPI(repo *fakeRepo) http.Handler {
	return New(repo, repo, nil, nil, quietLogger(), func() time.Time { return fixedNow }).Routes()
}

func TestHealthzReturnsOKEvenWhenDatabaseIsDown(t *testing.T) {
	repo := newFakeRepo()
	repo.err = errors.New("database down")
	rec := httptest.NewRecorder()

	newTestAPI(repo).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if got, want := rec.Body.String(), "{\"status\":\"ok\"}\n"; got != want {
		t.Errorf("body = %q, want %q", got, want)
	}
}

func TestReadyz(t *testing.T) {
	tests := []struct {
		name       string
		repoErr    error
		wantStatus int
	}{
		{"database answers", nil, http.StatusOK},
		{"database down", errors.New("connection refused"), http.StatusServiceUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeRepo()
			repo.err = tt.repoErr
			rec := httptest.NewRecorder()

			newTestAPI(repo).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))

			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
		})
	}
}

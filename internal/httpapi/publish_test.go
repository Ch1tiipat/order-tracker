package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// newPublishingAPI returns a handler with a fake publisher. Logs go to the
// returned buffer as JSON so tests can check what was logged.
func newPublishingAPI(repo *fakeRepo, pub *fakePublisher) (http.Handler, *bytes.Buffer) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	return New(repo, repo, nil, pub, logger, func() time.Time { return fixedNow }).Routes(), &logs
}

func createdID(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body createOrderResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode create response: %v (body %q)", err, rec.Body.String())
	}
	return body.ID
}

func TestCreateOrderPublishesEvent(t *testing.T) {
	repo, pub := newFakeRepo(), &fakePublisher{}
	handler, _ := newPublishingAPI(repo, pub)

	rec := postOrder(t, handler, "application/json", validBody)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201", rec.Code)
	}
	if len(pub.published) != 1 {
		t.Fatalf("published %d events, want 1", len(pub.published))
	}
	got := pub.published[0]
	if got.ID != createdID(t, rec) || got.TotalSatang != 70_000 || !got.CreatedAt.Equal(fixedNow) {
		t.Errorf("published order %+v, want the saved order with its id", got)
	}
}

func TestCreateOrderPublishFailureStillReturns201(t *testing.T) {
	repo, pub := newFakeRepo(), &fakePublisher{err: errors.New("kafka: dial tcp: connection refused")}
	handler, logs := newPublishingAPI(repo, pub)

	rec := postOrder(t, handler, "application/json", validBody)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201 (README policy 4)", rec.Code)
	}
	id := createdID(t, rec)
	if _, saved := repo.orders[id]; !saved {
		t.Errorf("order %s is not in the repository", id)
	}
	// The log line must be an error and name the order, so someone can find it.
	logged := logs.String()
	if !strings.Contains(logged, `"level":"ERROR"`) || !strings.Contains(logged, `"orderId":"`+id+`"`) {
		t.Errorf("log = %s, want an ERROR line with orderId %s", logged, id)
	}
}

func TestCreateOrderDatabaseErrorDoesNotPublish(t *testing.T) {
	repo, pub := newFakeRepo(), &fakePublisher{}
	repo.err = errors.New("mongo down")
	handler, _ := newPublishingAPI(repo, pub)

	rec := postOrder(t, handler, "application/json", validBody)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if len(pub.published) != 0 {
		t.Errorf("published %d events, want 0: an unsaved order must not have an event", len(pub.published))
	}
}

func TestCreateOrderPublishIgnoresRequestCancellation(t *testing.T) {
	repo, pub := newFakeRepo(), &fakePublisher{}
	handler, _ := newPublishingAPI(repo, pub)

	// A request whose context is already cancelled, like a client that hung
	// up right after sending. The fake repo ignores ctx, so Create succeeds.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequest(http.MethodPost, "/orders", strings.NewReader(validBody)).WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(httptest.NewRecorder(), req)

	if len(pub.ctxErrs) != 1 {
		t.Fatalf("publish calls = %d, want 1", len(pub.ctxErrs))
	}
	if pub.ctxErrs[0] != nil {
		t.Errorf("publisher ctx.Err() = %v, want nil: the event must still be sent", pub.ctxErrs[0])
	}
}

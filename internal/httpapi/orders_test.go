package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"order-tracker/internal/order"
)

const validBody = `{"items":[{"sku":"BOOK-001","qty":2,"unitPriceSatang":35000}]}`

func postOrder(t *testing.T, handler http.Handler, contentType, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/orders", strings.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

// errorCode reads error.code from an error response body.
func errorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body errorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("response is not the error JSON shape: %v (body %q)", err, rec.Body.String())
	}
	return body.Error.Code
}

func TestCreateOrderSuccess(t *testing.T) {
	repo := newFakeRepo()
	rec := postOrder(t, newTestAPI(repo), "application/json; charset=utf-8", validBody)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201 (body %q)", rec.Code, rec.Body.String())
	}
	var got createOrderResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if got.Status != order.StatusPending || got.ID == "" {
		t.Errorf("response = %+v, want an id and status pending", got)
	}
	if loc := rec.Header().Get("Location"); loc != "/orders/"+got.ID {
		t.Errorf("Location = %q, want %q", loc, "/orders/"+got.ID)
	}
	saved := repo.orders[got.ID]
	if saved.TotalSatang != 70_000 {
		t.Errorf("saved TotalSatang = %d, want 70000", saved.TotalSatang)
	}
}

func TestCreateOrderRejectsBadRequests(t *testing.T) {
	tests := []struct {
		name        string
		contentType string
		body        string
		wantStatus  int
		wantCode    string
	}{
		{"missing content type", "", validBody, http.StatusUnsupportedMediaType, "unsupported_media_type"},
		{"wrong content type", "text/plain", validBody, http.StatusUnsupportedMediaType, "unsupported_media_type"},
		{"not json", "application/json", `not json`, http.StatusBadRequest, "invalid_body"},
		{"unknown field totalSatang", "application/json",
			`{"items":[{"sku":"A","qty":1,"unitPriceSatang":1}],"totalSatang":1}`, http.StatusBadRequest, "invalid_body"},
		{"qty is a decimal", "application/json",
			`{"items":[{"sku":"A","qty":1.5,"unitPriceSatang":1}]}`, http.StatusBadRequest, "invalid_body"},
		{"price bigger than int64", "application/json",
			`{"items":[{"sku":"A","qty":1,"unitPriceSatang":9223372036854775808}]}`, http.StatusBadRequest, "invalid_body"},
		{"two objects", "application/json", validBody + validBody, http.StatusBadRequest, "invalid_body"},
		{"no items", "application/json", `{"items":[]}`, http.StatusBadRequest, "validation_failed"},
		{"qty zero", "application/json",
			`{"items":[{"sku":"A","qty":0,"unitPriceSatang":1}]}`, http.StatusBadRequest, "validation_failed"},
		{"body too large", "application/json",
			`{"items":[{"sku":"` + strings.Repeat("A", maxBodyBytes) + `","qty":1,"unitPriceSatang":1}]}`,
			http.StatusRequestEntityTooLarge, "body_too_large"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeRepo()
			rec := postOrder(t, newTestAPI(repo), tt.contentType, tt.body)

			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d (body %q)", rec.Code, tt.wantStatus, rec.Body.String())
			}
			if code := errorCode(t, rec); code != tt.wantCode {
				t.Errorf("error code = %q, want %q", code, tt.wantCode)
			}
			if len(repo.orders) != 0 {
				t.Errorf("repository has %d orders, want 0: rejected requests must not be saved", len(repo.orders))
			}
		})
	}
}

func TestCreateOrderDatabaseErrorReturns500WithoutDetails(t *testing.T) {
	repo := newFakeRepo()
	repo.err = errors.New("mongo: secret-host:27017 unreachable")

	rec := postOrder(t, newTestAPI(repo), "application/json", validBody)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "secret-host") {
		t.Errorf("response leaks internal error details: %q", rec.Body.String())
	}
}

func TestGetOrder(t *testing.T) {
	repo := newFakeRepo()
	handler := newTestAPI(repo)
	created := postOrder(t, handler, "application/json", validBody)
	var createdBody createOrderResponse
	if err := json.Unmarshal(created.Body.Bytes(), &createdBody); err != nil {
		t.Fatalf("decode create response: %v", err)
	}

	tests := []struct {
		name       string
		id         string
		wantStatus int
	}{
		{"found", createdBody.ID, http.StatusOK},
		{"not found", "ffffffffffffffffffffffff", http.StatusNotFound},
		{"malformed id", "not-an-id", http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/orders/"+tt.id, nil))
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d (body %q)", rec.Code, tt.wantStatus, rec.Body.String())
			}
		})
	}

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/orders/"+createdBody.ID, nil))
	want := `{"id":"` + createdBody.ID + `","items":[{"sku":"BOOK-001","qty":2,"unitPriceSatang":35000}],` +
		`"totalSatang":70000,"status":"pending","createdAt":"2026-11-29T04:15:00.123Z","updatedAt":"2026-11-29T04:15:00.123Z"}` + "\n"
	if rec.Body.String() != want {
		t.Errorf("body =\n%s\nwant\n%s", rec.Body.String(), want)
	}
}

func TestWrongMethodReturns405(t *testing.T) {
	rec := httptest.NewRecorder()
	newTestAPI(newFakeRepo()).ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/orders", nil))

	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("status = %d, want 405", rec.Code)
	}
	if allow := rec.Header().Get("Allow"); allow != "POST" {
		t.Errorf("Allow = %q, want %q", allow, "POST")
	}
}

// getWithCache creates one order, then returns a handler that uses cache,
// the repo and the new order id.
func getWithCache(t *testing.T, cache *fakeCache) (http.Handler, *fakeRepo, string) {
	t.Helper()
	repo := newFakeRepo()
	handler := New(repo, repo, cache, nil, quietLogger(), func() time.Time { return fixedNow }).Routes()
	created := postOrder(t, handler, "application/json", validBody)
	var body createOrderResponse
	if err := json.Unmarshal(created.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	return handler, repo, body.ID
}

func getOrderRequest(handler http.Handler, id string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/orders/"+id, nil))
	return rec
}

func TestGetOrderMissThenHit(t *testing.T) {
	cache := newFakeCache()
	handler, repo, id := getWithCache(t, cache)

	first := getOrderRequest(handler, id)
	if first.Code != http.StatusOK || first.Header().Get("X-Cache") != "MISS" {
		t.Fatalf("first GET: status=%d X-Cache=%q, want 200 MISS", first.Code, first.Header().Get("X-Cache"))
	}
	if cache.setCalls != 1 {
		t.Errorf("Set calls after MISS = %d, want 1", cache.setCalls)
	}

	second := getOrderRequest(handler, id)
	if second.Code != http.StatusOK || second.Header().Get("X-Cache") != "HIT" {
		t.Fatalf("second GET: status=%d X-Cache=%q, want 200 HIT", second.Code, second.Header().Get("X-Cache"))
	}
	if repo.getCalls != 1 {
		t.Errorf("database Get calls = %d, want 1 (the HIT must not read the database)", repo.getCalls)
	}
	if first.Body.String() != second.Body.String() {
		t.Errorf("HIT body = %s, want the MISS body %s", second.Body.String(), first.Body.String())
	}
}

func TestGetOrderCacheGetErrorBypassesCache(t *testing.T) {
	cache := newFakeCache()
	cache.getErr = errors.New("redis: connection refused")
	handler, _, id := getWithCache(t, cache)

	rec := getOrderRequest(handler, id)
	if rec.Code != http.StatusOK || rec.Header().Get("X-Cache") != "BYPASS" {
		t.Fatalf("status=%d X-Cache=%q, want 200 BYPASS", rec.Code, rec.Header().Get("X-Cache"))
	}
	if cache.setCalls != 0 {
		t.Errorf("Set calls = %d, want 0 (skip Set when Get already failed)", cache.setCalls)
	}
}

func TestGetOrderCacheSetErrorStillMiss(t *testing.T) {
	cache := newFakeCache()
	cache.setErr = errors.New("redis: i/o timeout")
	handler, _, id := getWithCache(t, cache)

	rec := getOrderRequest(handler, id)
	if rec.Code != http.StatusOK || rec.Header().Get("X-Cache") != "MISS" {
		t.Fatalf("status=%d X-Cache=%q, want 200 MISS", rec.Code, rec.Header().Get("X-Cache"))
	}
}

func TestGetOrderWithoutCacheIsBypass(t *testing.T) {
	repo := newFakeRepo()
	handler := newTestAPI(repo) // cache is nil
	created := postOrder(t, handler, "application/json", validBody)
	var body createOrderResponse
	if err := json.Unmarshal(created.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode create response: %v", err)
	}

	rec := getOrderRequest(handler, body.ID)
	if rec.Code != http.StatusOK || rec.Header().Get("X-Cache") != "BYPASS" {
		t.Fatalf("status=%d X-Cache=%q, want 200 BYPASS", rec.Code, rec.Header().Get("X-Cache"))
	}
}

func TestGetOrderNotFoundIsNotCached(t *testing.T) {
	cache := newFakeCache()
	handler, _, _ := getWithCache(t, cache)

	rec := getOrderRequest(handler, "ffffffffffffffffffffffff")
	if rec.Code != http.StatusNotFound || rec.Header().Get("X-Cache") != "MISS" {
		t.Fatalf("status=%d X-Cache=%q, want 404 MISS", rec.Code, rec.Header().Get("X-Cache"))
	}
	if cache.setCalls != 0 {
		t.Errorf("Set calls = %d, want 0 (404 is not cached)", cache.setCalls)
	}
}

func TestGetOrderNoXCacheOn400And500(t *testing.T) {
	cache := newFakeCache()
	handler, repo, id := getWithCache(t, cache)

	bad := getOrderRequest(handler, "not-an-id")
	if bad.Code != http.StatusBadRequest || bad.Header().Get("X-Cache") != "" {
		t.Errorf("400: status=%d X-Cache=%q, want 400 and no header", bad.Code, bad.Header().Get("X-Cache"))
	}

	repo.err = errors.New("mongo down")
	failed := getOrderRequest(handler, id)
	if failed.Code != http.StatusInternalServerError || failed.Header().Get("X-Cache") != "" {
		t.Errorf("500: status=%d X-Cache=%q, want 500 and no header", failed.Code, failed.Header().Get("X-Cache"))
	}
}

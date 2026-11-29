package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"time"

	"order-tracker/internal/order"
)

// maxBodyBytes is the contract limit for a request body: 64 KiB.
const maxBodyBytes = 64 << 10

// The JSON shapes below belong to the API contract. They are separate from
// order.Order so the domain model can change without changing the API.

type createOrderRequest struct {
	Items []itemJSON `json:"items"`
}

type itemJSON struct {
	SKU             string `json:"sku"`
	Qty             int64  `json:"qty"`
	UnitPriceSatang int64  `json:"unitPriceSatang"`
}

type createOrderResponse struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

type orderResponse struct {
	ID          string     `json:"id"`
	Items       []itemJSON `json:"items"`
	TotalSatang int64      `json:"totalSatang"`
	Status      string     `json:"status"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
}

func (a *API) createOrder(w http.ResponseWriter, r *http.Request) {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "Content-Type must be application/json")
		return
	}

	var req createOrderRequest
	if status, code, msg := decodeJSONBody(w, r, &req); status != 0 {
		writeError(w, status, code, msg)
		return
	}

	items := make([]order.Item, len(req.Items))
	for i, it := range req.Items {
		items[i] = order.Item{SKU: it.SKU, Qty: it.Qty, UnitPriceSatang: it.UnitPriceSatang}
	}
	newOrder, err := order.New(items, a.now())
	var vErr *order.ValidationError
	if errors.As(err, &vErr) {
		writeError(w, http.StatusBadRequest, "validation_failed", vErr.Error())
		return
	}
	if err != nil {
		a.internalError(w, "build order", err)
		return
	}

	id, err := a.repo.Create(r.Context(), newOrder)
	if err != nil {
		a.internalError(w, "save order", err)
		return
	}
	w.Header().Set("Location", "/orders/"+id)
	writeJSON(w, http.StatusCreated, createOrderResponse{ID: id, Status: newOrder.Status})
}

// decodeJSONBody reads one JSON object into dst. On failure it returns the
// HTTP status, error code and message to send; on success status is 0.
func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any) (status int, code, msg string) {
	// MaxBytesReader stops reading after the limit, so a huge body cannot
	// fill the server's memory.
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	if err := dec.Decode(dst); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return http.StatusRequestEntityTooLarge, "body_too_large", "request body must not exceed 64 KiB"
		}
		return http.StatusBadRequest, "invalid_body", "request body is not valid JSON for this endpoint: " + err.Error()
	}
	// A second Decode must hit the end of the body. Anything else means extra
	// data after the object, such as two JSON objects back to back.
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return http.StatusRequestEntityTooLarge, "body_too_large", "request body must not exceed 64 KiB"
		}
		return http.StatusBadRequest, "invalid_body", "request body must contain a single JSON object"
	}
	return 0, "", ""
}

func (a *API) getOrder(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !order.ValidID(id) {
		writeError(w, http.StatusBadRequest, "invalid_id", "id must be a 24-character hex string")
		return
	}

	found, err := a.repo.Get(r.Context(), id)
	if errors.Is(err, order.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "order not found")
		return
	}
	if err != nil {
		a.internalError(w, "load order", err)
		return
	}
	writeJSON(w, http.StatusOK, toOrderResponse(found))
}

func toOrderResponse(o order.Order) orderResponse {
	items := make([]itemJSON, len(o.Items))
	for i, it := range o.Items {
		items[i] = itemJSON{SKU: it.SKU, Qty: it.Qty, UnitPriceSatang: it.UnitPriceSatang}
	}
	return orderResponse{
		ID:          o.ID,
		Items:       items,
		TotalSatang: o.TotalSatang,
		Status:      o.Status,
		CreatedAt:   o.CreatedAt.UTC(),
		UpdatedAt:   o.UpdatedAt.UTC(),
	}
}

// internalError logs the real cause and sends the client a generic 500,
// so internal details (hosts, queries) never leak in responses.
func (a *API) internalError(w http.ResponseWriter, action string, err error) {
	a.logger.Error("request failed", "action", action, "error", err)
	writeError(w, http.StatusInternalServerError, "internal", "internal server error")
}

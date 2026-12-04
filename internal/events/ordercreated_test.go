package events

import (
	"errors"
	"testing"
	"time"

	"order-tracker/internal/order"
)

const validID = "6743a1f0c2b9e4a1d0f3b2c1"

func TestOrderCreatedEncodeMatchesContract(t *testing.T) {
	o := order.Order{
		ID:          validID,
		TotalSatang: 70_000,
		CreatedAt:   time.Date(2026, 11, 29, 4, 15, 0, 123_000_000, time.UTC),
	}

	raw, err := NewOrderCreated(o).Encode()
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}

	// The exact JSON from README section 3.
	want := `{"schemaVersion":1,"orderId":"6743a1f0c2b9e4a1d0f3b2c1","totalSatang":70000,"createdAt":"2026-11-29T04:15:00.123Z"}`
	if string(raw) != want {
		t.Errorf("Encode =\n%s\nwant\n%s", raw, want)
	}
}

func TestDecodeOrderCreatedRoundTrip(t *testing.T) {
	in := NewOrderCreated(order.Order{ID: validID, TotalSatang: 5, CreatedAt: time.Now().Truncate(time.Millisecond)})
	raw, err := in.Encode()
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}

	out, err := DecodeOrderCreated(raw)
	if err != nil {
		t.Fatalf("DecodeOrderCreated: %v", err)
	}
	if out.OrderID != in.OrderID || out.TotalSatang != in.TotalSatang || !out.CreatedAt.Equal(in.CreatedAt) {
		t.Errorf("decoded %+v, want %+v", out, in)
	}
}

func TestDecodeOrderCreatedAllowsUnknownFields(t *testing.T) {
	raw := `{"schemaVersion":1,"orderId":"` + validID + `","totalSatang":1,"createdAt":"2026-11-29T04:15:00.123Z","note":"new field"}`
	if _, err := DecodeOrderCreated([]byte(raw)); err != nil {
		t.Errorf("DecodeOrderCreated: %v, want nil", err)
	}
}

func TestDecodeOrderCreatedRejectsBadMessages(t *testing.T) {
	tests := map[string]string{
		"broken json":      `{"schemaVersion":1,`,
		"version 2":        `{"schemaVersion":2,"orderId":"` + validID + `"}`,
		"missing version":  `{"orderId":"` + validID + `"}`,
		"bad order id":     `{"schemaVersion":1,"orderId":"not-an-id"}`,
		"missing order id": `{"schemaVersion":1}`,
		"not an object":    `"hello"`,
	}
	for name, raw := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := DecodeOrderCreated([]byte(raw)); err == nil {
				t.Fatal("DecodeOrderCreated returned nil error, want an error")
			}
		})
	}
}

func TestDecodeOrderCreatedVersionErrorIsDetectable(t *testing.T) {
	_, err := DecodeOrderCreated([]byte(`{"schemaVersion":2,"orderId":"` + validID + `"}`))
	if !errors.Is(err, ErrUnsupportedVersion) {
		t.Errorf("error = %v, want ErrUnsupportedVersion", err)
	}
}

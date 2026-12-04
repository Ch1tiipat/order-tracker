// Package events holds the Kafka event formats from the README contract.
// orders-api encodes them and orders-worker decodes them, so both sides
// share one definition. The package does not know about Kafka itself.
package events

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"order-tracker/internal/order"
)

// TopicOrderCreated is the topic of the "order created" event (README section 3).
const TopicOrderCreated = "orders.created"

// OrderCreatedSchemaVersion is the only version of OrderCreated this code
// understands. A consumer that reads another version must not guess.
const OrderCreatedSchemaVersion = 1

// ErrUnsupportedVersion means the event has a schemaVersion we do not know.
var ErrUnsupportedVersion = errors.New("unsupported schemaVersion")

// OrderCreated is the value of an orders.created message. The message key
// is the order id, so all events of one order go to the same partition.
type OrderCreated struct {
	SchemaVersion int       `json:"schemaVersion"`
	OrderID       string    `json:"orderId"`
	TotalSatang   int64     `json:"totalSatang"`
	CreatedAt     time.Time `json:"createdAt"`
}

// NewOrderCreated builds the event for a saved order (o.ID must be set).
func NewOrderCreated(o order.Order) OrderCreated {
	return OrderCreated{
		SchemaVersion: OrderCreatedSchemaVersion,
		OrderID:       o.ID,
		TotalSatang:   o.TotalSatang,
		CreatedAt:     o.CreatedAt.UTC(),
	}
}

// Encode returns the JSON value of the event.
func (e OrderCreated) Encode() ([]byte, error) {
	return json.Marshal(e)
}

// DecodeOrderCreated parses a message value. It fails when the JSON is
// broken, the schemaVersion is not 1, or orderId is not a valid order id.
// Unknown extra fields are allowed, so a producer may add fields later
// without breaking this consumer.
func DecodeOrderCreated(raw []byte) (OrderCreated, error) {
	var e OrderCreated
	if err := json.Unmarshal(raw, &e); err != nil {
		return OrderCreated{}, fmt.Errorf("decode orders.created: %w", err)
	}
	if e.SchemaVersion != OrderCreatedSchemaVersion {
		return OrderCreated{}, fmt.Errorf("%w: %d", ErrUnsupportedVersion, e.SchemaVersion)
	}
	if !order.ValidID(e.OrderID) {
		return OrderCreated{}, fmt.Errorf("decode orders.created: invalid orderId %q", e.OrderID)
	}
	return e, nil
}

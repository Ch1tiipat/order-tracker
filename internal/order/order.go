// Package order holds the Order model and its business rules.
// It does not know about HTTP or MongoDB.
package order

import (
	"errors"
	"fmt"
	"regexp"
	"time"
)

// Order statuses. The only allowed change is StatusPending -> StatusProcessed.
const (
	StatusPending   = "pending"
	StatusProcessed = "processed"
)

// Limits from the contract in README. Together they keep TotalSatang at or
// below 100 * 10_000 * 100_000_000 = 1e14, far below the int64 maximum.
const (
	MaxItems           = 100
	MaxQty             = 10_000
	MaxUnitPriceSatang = 100_000_000
)

// ErrNotFound means no order has the requested id.
var ErrNotFound = errors.New("order not found")

// ErrInvalidID means the id is not a 24-character hex string.
var ErrInvalidID = errors.New("invalid order id")

var (
	skuPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	idPattern  = regexp.MustCompile(`^[0-9a-fA-F]{24}$`)
)

// Item is one line of an order. Money is in satang (1 baht = 100 satang).
type Item struct {
	SKU             string
	Qty             int64
	UnitPriceSatang int64
}

// Order is one customer order.
type Order struct {
	ID          string
	Items       []Item
	TotalSatang int64
	Status      string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// ValidationError says which field broke which rule.
type ValidationError struct {
	Field  string
	Reason string
}

func (e *ValidationError) Error() string {
	return e.Field + ": " + e.Reason
}

// New checks the items and builds a pending order. The ID stays empty:
// the repository assigns it when it saves the order.
func New(items []Item, now time.Time) (Order, error) {
	if err := ValidateItems(items); err != nil {
		return Order{}, err
	}
	// MongoDB stores dates with millisecond precision. Truncating here means
	// the order we return equals the order we read back later.
	created := now.UTC().Truncate(time.Millisecond)
	return Order{
		Items:       items,
		TotalSatang: Total(items),
		Status:      StatusPending,
		CreatedAt:   created,
		UpdatedAt:   created,
	}, nil
}

// ValidateItems returns the first rule that items break, or nil.
func ValidateItems(items []Item) error {
	if len(items) == 0 {
		return &ValidationError{Field: "items", Reason: "must contain at least 1 item"}
	}
	if len(items) > MaxItems {
		return &ValidationError{Field: "items", Reason: fmt.Sprintf("must contain at most %d items", MaxItems)}
	}
	for i, item := range items {
		prefix := fmt.Sprintf("items[%d].", i)
		if !skuPattern.MatchString(item.SKU) {
			return &ValidationError{Field: prefix + "sku", Reason: "must be 1-64 characters of A-Z, a-z, 0-9, - or _"}
		}
		if item.Qty < 1 || item.Qty > MaxQty {
			return &ValidationError{Field: prefix + "qty", Reason: fmt.Sprintf("must be between 1 and %d", MaxQty)}
		}
		if item.UnitPriceSatang < 0 || item.UnitPriceSatang > MaxUnitPriceSatang {
			return &ValidationError{Field: prefix + "unitPriceSatang", Reason: fmt.Sprintf("must be between 0 and %d", MaxUnitPriceSatang)}
		}
	}
	return nil
}

// Total adds up qty * unitPriceSatang. Call it only on validated items:
// the limits above are what make this multiplication safe from overflow.
func Total(items []Item) int64 {
	var total int64
	for _, item := range items {
		total += item.Qty * item.UnitPriceSatang
	}
	return total
}

// ValidID reports whether id has the API format of an order id.
func ValidID(id string) bool {
	return idPattern.MatchString(id)
}

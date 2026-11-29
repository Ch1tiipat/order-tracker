package order

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func validItem() Item {
	return Item{SKU: "BOOK-001", Qty: 2, UnitPriceSatang: 35_000}
}

func TestNewBuildsPendingOrder(t *testing.T) {
	now := time.Date(2026, 11, 29, 11, 15, 0, 123_456_789, time.FixedZone("ICT", 7*60*60))

	got, err := New([]Item{validItem(), {SKU: "PEN_9", Qty: 3, UnitPriceSatang: 1_000}}, now)
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}
	if got.TotalSatang != 73_000 {
		t.Errorf("TotalSatang = %d, want 73000", got.TotalSatang)
	}
	if got.Status != StatusPending {
		t.Errorf("Status = %q, want %q", got.Status, StatusPending)
	}
	wantTime := time.Date(2026, 11, 29, 4, 15, 0, 123_000_000, time.UTC)
	if !got.CreatedAt.Equal(wantTime) || got.CreatedAt.Location() != time.UTC {
		t.Errorf("CreatedAt = %v, want %v in UTC", got.CreatedAt, wantTime)
	}
	if !got.UpdatedAt.Equal(got.CreatedAt) {
		t.Errorf("UpdatedAt = %v, want same as CreatedAt", got.UpdatedAt)
	}
}

func TestTotalAtLimitsFitsInJSONSafeRange(t *testing.T) {
	items := make([]Item, MaxItems)
	for i := range items {
		items[i] = Item{SKU: "MAX", Qty: MaxQty, UnitPriceSatang: MaxUnitPriceSatang}
	}
	if err := ValidateItems(items); err != nil {
		t.Fatalf("items at the limits should be valid: %v", err)
	}
	const maxSafeJSONInteger = 1<<53 - 1
	if got := Total(items); got != 100_000_000_000_000 || got > maxSafeJSONInteger {
		t.Errorf("Total = %d, want 1e14 (and <= 2^53-1)", got)
	}
}

func TestValidateItemsRejectsBrokenRules(t *testing.T) {
	tooMany := make([]Item, MaxItems+1)
	for i := range tooMany {
		tooMany[i] = validItem()
	}
	with := func(change func(*Item)) []Item {
		item := validItem()
		change(&item)
		return []Item{item}
	}

	tests := []struct {
		name      string
		items     []Item
		wantField string
	}{
		{"no items", nil, "items"},
		{"too many items", tooMany, "items"},
		{"empty sku", with(func(i *Item) { i.SKU = "" }), "items[0].sku"},
		{"sku too long", with(func(i *Item) { i.SKU = strings.Repeat("A", 65) }), "items[0].sku"},
		{"sku with space", with(func(i *Item) { i.SKU = "BOOK 1" }), "items[0].sku"},
		{"qty zero", with(func(i *Item) { i.Qty = 0 }), "items[0].qty"},
		{"qty above max", with(func(i *Item) { i.Qty = MaxQty + 1 }), "items[0].qty"},
		{"negative price", with(func(i *Item) { i.UnitPriceSatang = -1 }), "items[0].unitPriceSatang"},
		{"price above max", with(func(i *Item) { i.UnitPriceSatang = MaxUnitPriceSatang + 1 }), "items[0].unitPriceSatang"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateItems(tt.items)
			var vErr *ValidationError
			if !errors.As(err, &vErr) {
				t.Fatalf("error = %v, want *ValidationError", err)
			}
			if vErr.Field != tt.wantField {
				t.Errorf("Field = %q, want %q", vErr.Field, tt.wantField)
			}
		})
	}
}

func TestValidateItemsAcceptsBoundaryValues(t *testing.T) {
	items := []Item{
		{SKU: strings.Repeat("a", 64), Qty: 1, UnitPriceSatang: 0},
		{SKU: "x", Qty: MaxQty, UnitPriceSatang: MaxUnitPriceSatang},
	}
	if err := ValidateItems(items); err != nil {
		t.Errorf("ValidateItems returned %v, want nil", err)
	}
}

func TestValidID(t *testing.T) {
	tests := map[string]bool{
		"6743a1f0c2b9e4a1d0f3b2c1":  true,
		"6743A1F0C2B9E4A1D0F3B2C1":  true,
		"6743a1f0c2b9e4a1d0f3b2c":   false, // 23 characters
		"6743a1f0c2b9e4a1d0f3b2c1a": false, // 25 characters
		"zz43a1f0c2b9e4a1d0f3b2c1":  false, // not hex
		"":                          false,
	}
	for id, want := range tests {
		if got := ValidID(id); got != want {
			t.Errorf("ValidID(%q) = %v, want %v", id, got, want)
		}
	}
}

package order_test

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gulmix/orders/internal/models/order"
)

func TestNewOrder(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		items     []order.Item
		wantTotal int64
	}{
		{
			name: "multiple items",
			items: []order.Item{
				{SKU: "book", Qty: 2, PriceCents: 1500},
				{SKU: "pen", Qty: 3, PriceCents: 125},
			},
			wantTotal: 3375,
		},
		{
			name:      "free item",
			items:     []order.Item{{SKU: "sample", Qty: 1, PriceCents: 0}},
			wantTotal: 0,
		},
		{
			name: "exactly MaxInt64",
			items: []order.Item{
				{SKU: "pen", Qty: 1, PriceCents: 1},
				{SKU: "book", Qty: 2, PriceCents: math.MaxInt64 / 2},
			},
			wantTotal: math.MaxInt64,
		},
	}

	id := uuid.MustParse("01941b65-4e12-7abc-8234-123456789abc")
	createdAt := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := order.NewOrder(id, "cust_1", slices.Clone(tt.items), createdAt)
			require.NoError(t, err)
			want := &order.Order{
				ID:         id,
				CustomerID: "cust_1",
				Items:      tt.items,
				Status:     "created",
				TotalCents: tt.wantTotal,
				CreatedAt:  createdAt,
			}
			assert.Equal(t, want, got)
		})
	}
}

func TestNewOrder_ItemsIsolationAndNormalization(t *testing.T) {
	t.Parallel()
	items := []order.Item{
		{SKU: "  book  ", Qty: 2, PriceCents: 1500},
		{SKU: "\tpen\n", Qty: 3, PriceCents: 125},
		{SKU: " sample ", Qty: 1, PriceCents: 0},
	}
	originalItems := slices.Clone(items)

	got, err := order.NewOrder(uuid.New(), "  cust_1  ", items, time.Now().UTC())
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, "cust_1", got.CustomerID)
	assert.Equal(t, originalItems, items, "входной слайс не должен меняться при нормализации")

	items[0] = order.Item{SKU: "notebook", Qty: 9, PriceCents: 999}
	assert.Equal(t, []order.Item{
		{SKU: "book", Qty: 2, PriceCents: 1500},
		{SKU: "pen", Qty: 3, PriceCents: 125},
		{SKU: "sample", Qty: 1, PriceCents: 0},
	}, got.Items)
	assert.Equal(t, int64(3375), got.TotalCents)
}

func TestNewOrder_Validation(t *testing.T) {
	t.Parallel()
	valid := order.Item{SKU: "book", Qty: 2, PriceCents: 1500}
	tests := []struct {
		name       string
		customerID string
		items      []order.Item
	}{
		{"empty customer ID", "", []order.Item{valid}},
		{"customer ID with only spaces", "   ", []order.Item{valid}},
		{"nil items", "cust_1", nil},
		{"empty items", "cust_1", []order.Item{}},
		{"empty SKU", "cust_1", []order.Item{{Qty: 1, PriceCents: 100}}},
		{"SKU with only spaces", "cust_1", []order.Item{{SKU: "   ", Qty: 1, PriceCents: 100}}},
		{"zero quantity", "cust_1", []order.Item{{SKU: "book", Qty: 0, PriceCents: 100}}},
		{"negative quantity", "cust_1", []order.Item{{SKU: "book", Qty: -1, PriceCents: 100}}},
		{"negative price in second item", "cust_1", []order.Item{valid, {SKU: "pen", Qty: 1, PriceCents: -1}}},
		{
			name:       "multiplication overflow",
			customerID: "cust_1",
			items: []order.Item{
				{SKU: "book", Qty: 2, PriceCents: math.MaxInt64/2 + 1},
			},
		},
		{
			name:       "addition overflow",
			customerID: "cust_1",
			items: []order.Item{
				{SKU: "book", Qty: 1, PriceCents: math.MaxInt64},
				{SKU: "pen", Qty: 1, PriceCents: 1},
			},
		},
	}

	id := uuid.MustParse("01941b65-4e12-7abc-8234-123456789abc")
	createdAt := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := order.NewOrder(id, tt.customerID, tt.items, createdAt)
			assert.ErrorIs(t, err, order.ErrValidation)
			assert.Nil(t, got)
		})
	}

	t.Run("nil order ID", func(t *testing.T) {
		got, err := order.NewOrder(uuid.Nil, "cust_1", []order.Item{valid}, createdAt)
		assert.ErrorIs(t, err, order.ErrValidation)
		assert.Nil(t, got)
	})

	t.Run("zero createdAt", func(t *testing.T) {
		got, err := order.NewOrder(id, "cust_1", []order.Item{valid}, time.Time{})
		assert.ErrorIs(t, err, order.ErrValidation)
		assert.Nil(t, got)
	})
}

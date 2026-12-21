package order_test

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	orderModel "github.com/gulmix/orders/internal/models/order"
	repository "github.com/gulmix/orders/internal/repositories/order"
)

func TestRepository_SaveAndGetOrder(t *testing.T) {
	t.Parallel()
	repo := repository.NewRepository()
	want := newTestOrder(uuid.Must(uuid.NewV7()), "customer_1")

	err := repo.SaveOrder(t.Context(), want)
	require.NoError(t, err)

	got, err := repo.GetOrder(t.Context(), want.ID)
	require.NoError(t, err)
	assert.Equal(t, want, got)
}

func TestRepository_GetOrderNotFound(t *testing.T) {
	t.Parallel()
	repo := repository.NewRepository()

	got, err := repo.GetOrder(t.Context(), uuid.New())
	assert.ErrorIs(t, err, orderModel.ErrNotFound)
	assert.Equal(t, orderModel.Order{}, got)
}

func TestRepository_CanceledContext(t *testing.T) {
	t.Parallel()
	repo := repository.NewRepository()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	ord := newTestOrder(uuid.Must(uuid.NewV7()), "customer_1")
	assert.ErrorIs(t, repo.SaveOrder(ctx, ord), context.Canceled)

	got, err := repo.GetOrder(ctx, ord.ID)
	assert.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, orderModel.Order{}, got)
}

func TestRepository_SaveOrderIsolation(t *testing.T) {
	t.Parallel()
	repo := repository.NewRepository()

	input := newTestOrder(uuid.Must(uuid.NewV7()), "customer_1")
	expected := input
	expected.Items = slices.Clone(input.Items)

	require.NoError(t, repo.SaveOrder(t.Context(), input))

	// Мутация входного слайса после сохранения не должна менять заказ в хранилище.
	input.Items[0].Qty = 999
	input.Items[1].PriceCents = 0

	gotAfterInputMutation, err := repo.GetOrder(t.Context(), expected.ID)
	require.NoError(t, err)
	require.Len(t, gotAfterInputMutation.Items, len(expected.Items))
	assert.Equal(t, expected, gotAfterInputMutation, "мутация входного слайса затронула сохранённый заказ")

	// Мутация возвращённого слайса не должна менять заказ в хранилище.
	gotAfterInputMutation.Items[0].Qty = 1000
	gotAfterInputMutation.Items[1].SKU = "mutated"

	gotAfterOutputMutation, err := repo.GetOrder(t.Context(), expected.ID)
	require.NoError(t, err)
	require.Len(t, gotAfterOutputMutation.Items, len(expected.Items))
	assert.Equal(t, expected, gotAfterOutputMutation, "мутация возвращённого слайса затронула сохранённый заказ")
}

func TestRepository_ConcurrentAccess(t *testing.T) {
	t.Parallel()
	repo := repository.NewRepository()

	const (
		goroutines = 16
		iterations = 500
	)

	expected := make([]orderModel.Order, goroutines*iterations)
	var wg sync.WaitGroup
	start := make(chan struct{})

	for g := range goroutines {
		workerID := g
		wg.Go(func() {
			<-start
			for i := range iterations {
				id, err := uuid.NewV7()
				if err != nil {
					t.Errorf("goroutine %d: failed to generate UUID: %v", workerID, err)
					return
				}
				want := orderModel.Order{
					ID:         id,
					CustomerID: fmt.Sprintf("customer_%d_%d", workerID, i),
					Status:     "created",
					Items: []orderModel.Item{
						{SKU: "item_1", Qty: i + 1, PriceCents: 100},
						{SKU: "item_2", Qty: 1, PriceCents: int64(workerID * 50)},
					},
					TotalCents: int64(i+1)*100 + int64(workerID*50),
					CreatedAt:  time.Date(2026, 1, 1, 12, 0, i%60, 0, time.UTC),
				}
				if err := repo.SaveOrder(t.Context(), want); err != nil {
					t.Errorf("goroutine %d: SaveOrder failed: %v", workerID, err)
					return
				}
				expected[workerID*iterations+i] = want

				got, err := repo.GetOrder(t.Context(), want.ID)
				if err != nil {
					t.Errorf("goroutine %d: GetOrder failed: %v", workerID, err)
					return
				}
				if !assert.ObjectsAreEqual(want, got) {
					t.Errorf("goroutine %d: GetOrder(%s) mismatch: got %+v, want %+v", workerID, want.ID, got, want)
					return
				}
			}
		})
	}

	close(start)
	wg.Wait()

	for i, want := range expected {
		if want.ID == uuid.Nil {
			continue
		}
		got, err := repo.GetOrder(t.Context(), want.ID)
		if err != nil {
			t.Errorf("order %d (%s): final GetOrder failed: %v", i, want.ID, err)
			continue
		}
		assert.Equal(t, want, got, "order %d (%s) mismatch after concurrent writes", i, want.ID)
	}
}

func newTestOrder(id uuid.UUID, customerID string) orderModel.Order {
	return orderModel.Order{
		ID:         id,
		CustomerID: customerID,
		Status:     "created",
		Items: []orderModel.Item{
			{SKU: "item_1", Qty: 2, PriceCents: 100},
			{SKU: "item_2", Qty: 1, PriceCents: 200},
		},
		TotalCents: 400,
		CreatedAt:  time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC),
	}
}

package order_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"

	"github.com/gulmix/orders/internal/models/order"
	repository "github.com/gulmix/orders/internal/repositories/order"
	service "github.com/gulmix/orders/internal/services/order"
)

func TestService_MakeOrder(t *testing.T) {
	// Внутри synctest время фиксировано, пока горутины не заблокированы.
	synctest.Test(t, func(t *testing.T) {
		repo := &repositorySpy{}
		svc := newService(repo)
		now := time.Now().UTC()
		items := []order.Item{{SKU: "book", Qty: 2, PriceCents: 1500}}

		got, err := svc.MakeOrder(t.Context(), "cust_1", slices.Clone(items))
		if err != nil {
			t.Fatalf("MakeOrder() error = %v", err)
		}
		if got.ID == uuid.Nil {
			t.Error("MakeOrder() returned a nil UUID")
		}

		want := order.Order{
			ID:         got.ID,
			CustomerID: "cust_1",
			Items:      items,
			Status:     "created",
			TotalCents: 3000,
			CreatedAt:  now,
		}
		checkOrder(t, "MakeOrder", got, want)
		if len(repo.saved) != 1 {
			t.Fatalf("SaveOrder() calls = %d, want 1", len(repo.saved))
		}
		checkOrder(t, "SaveOrder", repo.saved[0], want)
	})
}

func TestService_MakeOrder_DoesNotSaveInvalidOrder(t *testing.T) {
	repo := &repositorySpy{}
	got, err := newService(repo).MakeOrder(t.Context(), "cust_1", nil)

	if !errors.Is(err, order.ErrValidation) {
		t.Errorf("MakeOrder() error = %v, want ErrValidation", err)
	}
	checkOrder(t, "MakeOrder", got, order.Order{})
	if len(repo.saved) != 0 {
		t.Errorf("SaveOrder() called %d times for an invalid order", len(repo.saved))
	}
}

func TestService_MakeOrder_IDGenerationError(t *testing.T) {
	randErr := errors.New("random source unavailable")
	uuid.SetRand(iotest.ErrReader(randErr))
	t.Cleanup(func() { uuid.SetRand(nil) })

	repo := &repositorySpy{}
	items := []order.Item{{SKU: "book", Qty: 1, PriceCents: 100}}
	got, err := newService(repo).MakeOrder(t.Context(), "cust_1", items)

	if !errors.Is(err, randErr) {
		t.Errorf("MakeOrder() error = %v, want %v", err, randErr)
	}
	checkOrder(t, "MakeOrder", got, order.Order{})
	if len(repo.saved) != 0 {
		t.Errorf("SaveOrder() called %d times after ID generation failed", len(repo.saved))
	}
}

func TestService_MakeOrder_SaveError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		saveErr := errors.New("storage unavailable")
		repo := &repositorySpy{saveErr: saveErr}
		now := time.Now().UTC()
		items := []order.Item{{SKU: "book", Qty: 1, PriceCents: 100}}

		got, err := newService(repo).MakeOrder(t.Context(), "cust_1", slices.Clone(items))
		if !errors.Is(err, saveErr) {
			t.Errorf("MakeOrder() error = %v, want %v", err, saveErr)
		}
		checkOrder(t, "MakeOrder", got, order.Order{})
		if len(repo.saved) != 1 {
			t.Fatalf("SaveOrder() calls = %d, want 1", len(repo.saved))
		}
		wantSaved := order.Order{
			ID:         repo.saved[0].ID,
			CustomerID: "cust_1",
			Items:      items,
			Status:     "created",
			TotalCents: 100,
			CreatedAt:  now,
		}
		assert.NotEqual(t, uuid.Nil, repo.saved[0].ID)
		checkOrder(t, "SaveOrder", repo.saved[0], wantSaved)
	})
}

func TestService_GetOrder(t *testing.T) {
	id := uuid.MustParse("01941b65-4e12-7abc-8234-123456789abc")
	want := order.Order{
		ID:         id,
		CustomerID: "cust_1",
		Items:      []order.Item{{SKU: "book", Qty: 2, PriceCents: 1500}},
		Status:     "created",
		TotalCents: 3000,
		CreatedAt:  time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC),
	}
	readErr := errors.New("storage unavailable")
	tests := []struct {
		name    string
		result  order.Order
		repoErr error
		wantErr error
	}{
		{name: "found", result: want},
		{name: "not found", repoErr: fmt.Errorf("lookup: %w", order.ErrNotFound), wantErr: order.ErrNotFound},
		{name: "read failure", repoErr: readErr, wantErr: readErr},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &repositorySpy{result: tt.result, getErr: tt.repoErr}
			got, err := newService(repo).GetOrder(t.Context(), id.String())

			if !errors.Is(err, tt.wantErr) {
				t.Errorf("GetOrder() error = %v, want %v", err, tt.wantErr)
			}
			if !slices.Equal(repo.requested, []uuid.UUID{id}) {
				t.Errorf("repository lookups = %v, want [%s]", repo.requested, id)
			}
			checkOrder(t, "GetOrder", got, tt.result)
		})
	}
}

func TestService_GetOrder_InvalidID(t *testing.T) {
	const validUUID = "01941b65-4e12-7abc-8234-123456789abc"
	for _, id := range []string{
		"",
		"not-a-uuid",
		"01941b65-4e12-7abc-8234-123456789abz", // 36 символов, невалидный hex (ветка ошибки uuid.Parse)
		validUUID[:len(validUUID)-1],           // 35 символов (не хватает 1 символа)
		"x" + validUUID + "y",                  // 38 символов (лишние символы по краям)
		"{" + validUUID + "}",                  // 38 символов (Microsoft-формат в скобках, который принимает google/uuid)
		"urn:uuid:" + validUUID,                // 45 символов (URN-формат, который принимает google/uuid)
		strings.ReplaceAll(validUUID, "-", ""), // 32 символа (без дефисов, который принимает google/uuid)
	} {
		t.Run(fmt.Sprintf("id=%q", id), func(t *testing.T) {
			repo := &repositorySpy{}
			got, err := newService(repo).GetOrder(t.Context(), id)

			assert.ErrorIs(t, err, order.ErrNotFound, "GetOrder(%q)", id)
			checkOrder(t, "GetOrder", got, order.Order{})
			if len(repo.requested) != 0 {
				t.Errorf("unexpected repository lookups for invalid ID: %v", repo.requested)
			}
		})
	}
}

func TestService_ConcurrentCreateAndGet(t *testing.T) {
	svc := newService(repository.NewRepository())
	const count = 64
	ids := make([]uuid.UUID, count)
	var wg sync.WaitGroup

	for i := range count {
		wg.Go(func() {
			customerID := fmt.Sprintf("cust_%d", i)
			items := []order.Item{{SKU: "book", Qty: i + 1, PriceCents: 100}}

			created, err := svc.MakeOrder(t.Context(), customerID, items)
			if err != nil {
				t.Errorf("MakeOrder(%q) error = %v", customerID, err)
				return
			}
			ids[i] = created.ID

			got, err := svc.GetOrder(t.Context(), created.ID.String())
			if err != nil {
				t.Errorf("GetOrder(%s) error = %v", created.ID, err)
				return
			}
			checkOrder(t, "GetOrder", got, created)
		})
	}
	wg.Wait()

	seen := make(map[uuid.UUID]int, count)
	for i, id := range ids {
		if id == uuid.Nil {
			t.Errorf("cust_%d: missing order ID", i)
			continue
		}
		if prev, ok := seen[id]; ok {
			t.Errorf("cust_%d and cust_%d received the same order ID %s", prev, i, id)
		}
		seen[id] = i
	}
}

func TestService_NewServiceNilLogger(t *testing.T) {
	svc := service.NewService(repository.NewRepository(), nil)
	created, err := svc.MakeOrder(t.Context(), "cust_1", []order.Item{{SKU: "book", Qty: 1, PriceCents: 100}})
	if err != nil {
		t.Fatalf("MakeOrder() with nil logger error = %v", err)
	}
	got, err := svc.GetOrder(t.Context(), created.ID.String())
	if err != nil {
		t.Fatalf("GetOrder() with nil logger error = %v", err)
	}
	checkOrder(t, "GetOrder", got, created)
}

func newService(repo service.Repository) *service.Service {
	return service.NewService(repo, slog.New(slog.DiscardHandler))
}

func checkOrder(t *testing.T, operation string, got, want order.Order) {
	t.Helper()
	assert.Equal(t, want, got, "%s()", operation)
}

// Каждый последовательный сценарий получает собственный экземпляр.
type repositorySpy struct {
	saved     []order.Order
	saveErr   error
	requested []uuid.UUID
	result    order.Order
	getErr    error
}

func (r *repositorySpy) SaveOrder(_ context.Context, ord order.Order) error {
	// Фиксируем состояние на момент вызова, включая содержимое слайса.
	snapshot := ord
	snapshot.Items = slices.Clone(ord.Items)
	r.saved = append(r.saved, snapshot)
	return r.saveErr
}

func (r *repositorySpy) GetOrder(_ context.Context, id uuid.UUID) (order.Order, error) {
	r.requested = append(r.requested, id)
	return r.result, r.getErr
}

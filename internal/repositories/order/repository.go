// Package order — хранилище заказов.
//
// В Модуле 0 это карта в памяти. В Модуле 5 на её место встанет Postgres,
// и если границы проведены правильно, менять придётся только этот пакет.
package order

//00-хранилище в памяти

import (
	"context"
	"slices"
	"sync"

	"github.com/google/uuid"

	orderModel "github.com/gulmix/orders/internal/models/order"
)

type Repository struct {
	repository map[uuid.UUID]orderModel.Order
	mu         sync.RWMutex
}

// NewRepository создаёт новое хранилище заказов в памяти.
func NewRepository() *Repository {
	return &Repository{
		repository: make(map[uuid.UUID]orderModel.Order),
	}
}

// Сохраняет заказ в хранилище.
// Возвращает ошибку, если контекст отменён или не удалось сохранить заказ.
func (r *Repository) SaveOrder(ctx context.Context, ord orderModel.Order) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	ord.Items = slices.Clone(ord.Items)
	r.repository[ord.ID] = ord
	return nil
}

// Получает заказ из хранилища по ID.
// Возвращает ошибку, если контекст отменён или заказ не найден.
func (r *Repository) GetOrder(ctx context.Context, id uuid.UUID) (orderModel.Order, error) {
	if err := ctx.Err(); err != nil {
		return orderModel.Order{}, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()

	ord, ok := r.repository[id]
	if !ok {
		return orderModel.Order{}, orderModel.ErrNotFound
	}
	ord.Items = slices.Clone(ord.Items)
	return ord, nil
}

// Package order — хранилище заказов.
//
// В Модуле 0 это карта в памяти. В Модуле 5 на её место встанет Postgres,
// и если границы проведены правильно, менять придётся только этот пакет.
package order

//00-хранилище в памяти

import (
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
// Возвращает ошибку, если не удалось сохранить заказ.
func (r *Repository) SaveOrder(ord orderModel.Order) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	ord.Items = slices.Clone(ord.Items)
	r.repository[ord.ID] = ord
	return nil
}

// Получает заказ из хранилища по ID.
// Возвращает ошибку, если заказ не найден.
func (r *Repository) GetOrder(id uuid.UUID) (orderModel.Order, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	ord, ok := r.repository[id]
	if !ok {
		return orderModel.Order{}, orderModel.ErrNotFound
	}
	ord.Items = slices.Clone(ord.Items)
	return ord, nil
}

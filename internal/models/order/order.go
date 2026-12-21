// Package order — доменная модель заказа.
//
// Здесь живут типы предметной области и правила, которые к ним относятся.
// Пакет ничего не знает про HTTP, JSON и базу данных: он не импортирует
// net/http и не содержит тегов сериализации. Это проверяется на приёмке.
package order

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

// 00 - типы заказа и правила домена
var ErrValidation = errors.New("нарушены правила предметной области")
var ErrNotFound = errors.New("не найден такой заказ")

const StatusCreated = "created"

type Item struct {
	SKU        string
	Qty        int
	PriceCents int64
}

type Order struct {
	ID         uuid.UUID
	CustomerID string
	Status     string
	Items      []Item
	TotalCents int64
	CreatedAt  time.Time
}

// NewOrder создаёт новый заказ с указанными параметрами.
// Возвращает ошибку, если нарушены правила предметной области.
func NewOrder(id uuid.UUID, customerID string, items []Item, createdAt time.Time) (*Order, error) {
	customerID = strings.TrimSpace(customerID)
	items = slices.Clone(items)
	for i := range items {
		items[i].SKU = strings.TrimSpace(items[i].SKU)
	}
	if err := validate(id, customerID, items, createdAt); err != nil {
		return nil, err
	}
	total, err := calculateTotal(items)
	if err != nil {
		return nil, err
	}

	return &Order{
		ID:         id,
		CustomerID: customerID,
		Status:     StatusCreated,
		Items:      items,
		TotalCents: total,
		CreatedAt:  createdAt,
	}, nil
}
func calculateTotal(items []Item) (int64, error) {
	total := int64(0)
	for _, item := range items {
		if item.PriceCents > (math.MaxInt64-total)/int64(item.Qty) {
			return int64(0), fmt.Errorf("ошибка валидации заказа: order total overflow: %w", ErrValidation)
		}
		total += item.PriceCents * int64(item.Qty)
	}
	return total, nil
}
func validate(id uuid.UUID, customerID string, items []Item, createdAt time.Time) error {
	if id == uuid.Nil {
		return fmt.Errorf("invalid order ID: %w", ErrValidation)
	}
	if customerID == "" {
		return fmt.Errorf("customer_id is empty: %w", ErrValidation)
	}
	if len(items) == 0 {
		return fmt.Errorf("items is empty: %w", ErrValidation)
	}
	for i, item := range items {
		if item.Qty <= 0 || item.PriceCents < 0 || item.SKU == "" {
			return fmt.Errorf("invalid item %d: %w", i, ErrValidation)
		}
	}
	if createdAt.IsZero() {
		return fmt.Errorf("invalid created_at: %w", ErrValidation)
	}
	return nil
}

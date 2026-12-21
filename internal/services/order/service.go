// Package order — сервисный слой заказов: сценарии поверх домена и хранилища.
//
// Здесь решается, что вообще происходит: провалидировать, посчитать сумму,
// сходить в хранилище, вернуть доменную ошибку. Контроллер после этого
// занимается только переводом в HTTP.
package order

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	orderModel "github.com/gulmix/orders/internal/models/order"
)

type Repository interface {
	SaveOrder(ctx context.Context, ord orderModel.Order) error
	GetOrder(ctx context.Context, id uuid.UUID) (orderModel.Order, error)
}

type Service struct {
	repository Repository
	logger     *slog.Logger
}

func NewService(r Repository, l *slog.Logger) *Service {
	if l == nil {
		l = slog.Default()
	}
	return &Service{
		repository: r,
		logger:     l,
	}
}

func (s *Service) MakeOrder(ctx context.Context, customerID string, items []orderModel.Item) (orderModel.Order, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return orderModel.Order{}, fmt.Errorf("generate uuid: %w", err)
	}
	ord, err := orderModel.NewOrder(id, customerID, items, time.Now().UTC())
	if err != nil {
		return orderModel.Order{}, err
	}
	if err := s.repository.SaveOrder(ctx, *ord); err != nil {
		return orderModel.Order{}, fmt.Errorf("save order: %w", err)
	}
	s.logger.InfoContext(ctx, "Заказ создан",
		slog.Group("order",
			slog.String("id", ord.ID.String()),
			slog.Int64("total_cents", ord.TotalCents),
			slog.Int("items_count", len(ord.Items)),
		),
	)
	return *ord, nil
}

func (s *Service) GetOrder(ctx context.Context, rawID string) (orderModel.Order, error) {
	var ord orderModel.Order
	if len(rawID) != 36 {
		return ord, fmt.Errorf("invalid uuid length: %d: %w", len(rawID), orderModel.ErrNotFound)
	}
	id, err := uuid.Parse(rawID)
	if err != nil {
		return ord, fmt.Errorf("parse uuid: %w: %w", orderModel.ErrNotFound, err)
	}
	ord, err = s.repository.GetOrder(ctx, id)
	if err != nil {
		return ord, fmt.Errorf("get order: %w", err)
	}
	s.logger.DebugContext(ctx, "Заказ получен",
		slog.Group("order",
			slog.String("id", ord.ID.String()),
			slog.Int64("total_cents", ord.TotalCents),
			slog.Int("items_count", len(ord.Items)),
		),
	)
	return ord, nil
}

// Package order — HTTP-контроллер заказов: разбор запроса, вызов сервиса,
// перевод доменных ошибок в коды ответа.
//
// Единый формат ответа и коды ошибок — в соседнем пакете response.
package order

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"time"

	"github.com/gulmix/orders/internal/controllers/http/response"
	orderModel "github.com/gulmix/orders/internal/models/order"
	orderServices "github.com/gulmix/orders/internal/services/order"
)

// 00 - хендлеры, разбор запроса, коды

type Controller struct {
	service *orderServices.Service
}

// NewController создаёт контроллер.
func NewController(s *orderServices.Service) *Controller {
	return &Controller{
		service: s,
	}
}

var errJSONDecode = errors.New("не удалось разобрать JSON")

type orderRequestItemDTO struct {
	SKU        *string `json:"sku"`
	Qty        *int    `json:"qty"`
	PriceCents *int64  `json:"price_cents"` //для защиты от null в JSON
}
type orderRequestDTO struct {
	CustomerID *string                `json:"customer_id"`
	Items      *[]orderRequestItemDTO `json:"items"`
}

type orderResponseDTO struct {
	ID         string                 `json:"id"`
	CustomerID string                 `json:"customer_id"`
	Status     string                 `json:"status"`
	Items      []orderResponseItemDTO `json:"items"`
	TotalCents int64                  `json:"total_cents"`
	CreatedAt  string                 `json:"created_at"`
}
type orderResponseItemDTO struct {
	SKU        string `json:"sku"`
	Qty        int    `json:"qty"`
	PriceCents int64  `json:"price_cents"`
}

func (c *Controller) OrderPost(w http.ResponseWriter, r *http.Request) {

	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mt != "application/json" {
		writeDomainError(w, r, errJSONDecode)
		return
	}

	var receivedOrder *orderRequestDTO

	receivedOrder, err = decodeOrderRequest(w, r)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}

	if receivedOrder.CustomerID == nil {
		writeDomainError(w, r, fmt.Errorf("customer_id is null in JSON: %w", errJSONDecode))
		return
	}

	items, err := toDomain(receivedOrder)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}

	ord, err := c.service.MakeOrder(r.Context(), *receivedOrder.CustomerID, items)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}

	readyOrder := makeOrderResponse(ord)

	w.Header().Set("Location", "/orders/"+ord.ID.String())
	response.JSON(w, r, http.StatusCreated, readyOrder)
}

func (c *Controller) OrderGet(w http.ResponseWriter, r *http.Request) {

	id := r.PathValue("id")

	ord, err := c.service.GetOrder(r.Context(), id)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}

	readyOrder := makeOrderResponse(ord)

	response.JSON(w, r, http.StatusOK, readyOrder)
}
func decodeOrderRequest(w http.ResponseWriter, r *http.Request) (*orderRequestDTO, error) {
	const maxOrderBodyBytes = 1 << 20 // 1 MiB (или меньше, например 64 KiB)
	r.Body = http.MaxBytesReader(w, r.Body, maxOrderBodyBytes)

	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	var receivedOrder *orderRequestDTO
	if err := dec.Decode(&receivedOrder); err != nil || receivedOrder == nil {
		return nil, fmt.Errorf("не удалось разобрать JSON: %w", errJSONDecode)
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("не удалось разобрать JSON: %w", errJSONDecode)
	}

	return receivedOrder, nil
}

func toDomain(receivedOrder *orderRequestDTO) ([]orderModel.Item, error) {
	if receivedOrder.Items == nil {
		return nil, fmt.Errorf("items is null in JSON: %w", errJSONDecode)
	}
	items := make([]orderModel.Item, len(*receivedOrder.Items))
	for i, item := range *receivedOrder.Items {
		if item.PriceCents == nil {
			return nil, fmt.Errorf("item %d: price_cents is null in JSON: %w", i, errJSONDecode)
		}
		if item.Qty == nil {
			return nil, fmt.Errorf("item %d: qty is null in JSON: %w", i, errJSONDecode)
		}
		if item.SKU == nil {
			return nil, fmt.Errorf("item %d: sku is null in JSON: %w", i, errJSONDecode)
		}

		items[i] = orderModel.Item{
			SKU:        *item.SKU,
			Qty:        *item.Qty,
			PriceCents: *item.PriceCents,
		}
	}
	return items, nil
}

func makeOrderResponse(ord orderModel.Order) orderResponseDTO {
	readyOrder := orderResponseDTO{}

	readyOrder.ID = ord.ID.String()
	readyOrder.CustomerID = ord.CustomerID
	readyOrder.Status = ord.Status
	readyOrder.Items = make([]orderResponseItemDTO, len(ord.Items))
	for i := range ord.Items {
		readyOrder.Items[i] = orderResponseItemDTO{
			SKU:        ord.Items[i].SKU,
			Qty:        ord.Items[i].Qty,
			PriceCents: ord.Items[i].PriceCents,
		}
	}
	readyOrder.TotalCents = ord.TotalCents
	readyOrder.CreatedAt = ord.CreatedAt.UTC().Format(time.RFC3339)

	return readyOrder
}
func writeDomainError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, errJSONDecode):
		response.Error(w, r, http.StatusBadRequest, response.CodeBadRequest, "не удалось разобрать JSON")
	case errors.Is(err, orderModel.ErrValidation):
		response.Error(w, r, http.StatusUnprocessableEntity, response.CodeValidation, "нарушены правила предметной области")
	case errors.Is(err, orderModel.ErrNotFound):
		response.Error(w, r, http.StatusNotFound, response.CodeNotFound, "заказ не найден")
	default:
		slog.ErrorContext(r.Context(), "необработанная ошибка", slog.Any("error", err))
		response.Error(w, r, http.StatusInternalServerError, response.CodeInternal, "внутренняя ошибка сервиса")
	}
}

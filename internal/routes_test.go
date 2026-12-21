package internal_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gulmix/orders/internal"
	healthController "github.com/gulmix/orders/internal/controllers/http/health"
	orderController "github.com/gulmix/orders/internal/controllers/http/order"
	orderModel "github.com/gulmix/orders/internal/models/order"
	repository "github.com/gulmix/orders/internal/repositories/order"
	"github.com/gulmix/orders/internal/requestid"
	orderServices "github.com/gulmix/orders/internal/services/order"
)

func TestHealth(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := internal.InitRoutes(logger, healthController.NewController(), nil)

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()

	srv.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, ожидался %d", rec.Code, http.StatusOK)
	}

	var got map[string]string
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatalf("ответ не разобрался как JSON: %v", err)
	}
	if got["status"] != "ok" {
		t.Errorf(`status = %q, ожидался "ok"`, got["status"])
	}

	if rec.Header().Get(requestid.Header) == "" {
		t.Errorf("заголовок %s пустой", requestid.Header)
	}
}

func TestOrder_CreateAndGet(t *testing.T) {
	t.Parallel()
	srv := initHandler()

	body := `{"customer_id": "cust_1", "items": [{"sku": "book", "qty": 2, "price_cents": 1500}, {"sku": "pen", "qty": 3, "price_cents": 125}, {"sku": "sample", "qty": 1, "price_cents": 0}]}`

	start := time.Now().UTC().Truncate(time.Second)
	postRec := postOrder(srv, body)
	end := time.Now().UTC().Add(time.Second)

	require.Equal(t, http.StatusCreated, postRec.Code, "status должен быть 201")
	require.Equal(t, "application/json; charset=utf-8", postRec.Header().Get("Content-Type"))
	require.NotEmpty(t, postRec.Header().Get(requestid.Header))

	got := decodeOrderStrict(t, postRec.Body.Bytes())

	parsedID, err := uuid.Parse(got.ID)
	require.NoError(t, err, "ID должен быть валидным UUID")
	assert.Equal(t, uuid.Version(7), parsedID.Version())
	assert.NotEqual(t, uuid.Nil, parsedID)
	assert.Equal(t, "cust_1", got.CustomerID)
	assert.Equal(t, "created", got.Status)
	assert.Equal(t, []orderItemDTO{
		{SKU: "book", Qty: 2, PriceCents: 1500},
		{SKU: "pen", Qty: 3, PriceCents: 125},
		{SKU: "sample", Qty: 1, PriceCents: 0},
	}, got.Items)
	assert.Equal(t, int64(3375), got.TotalCents)

	createdAt, err := time.Parse(time.RFC3339, got.CreatedAt)
	require.NoError(t, err, "не удалось распарсить created_at %q", got.CreatedAt)
	assert.WithinRange(t, createdAt, start, end)

	assert.Equal(t, "/orders/"+got.ID, postRec.Header().Get("Location"))

	getRec := getOrder(srv, "/orders/"+got.ID)
	require.Equal(t, http.StatusOK, getRec.Code, "status должен быть 200")
	require.Equal(t, "application/json; charset=utf-8", getRec.Header().Get("Content-Type"))
	require.NotEmpty(t, getRec.Header().Get(requestid.Header))
	assert.Empty(t, getRec.Header().Get("Location"))

	gotGet := decodeOrderStrict(t, getRec.Body.Bytes())
	assert.Equal(t, got, gotGet)
}

func TestOrder_PreservePreviousOrders(t *testing.T) {
	t.Parallel()
	srv := initHandler()

	firstRec := postOrder(srv, `{"customer_id": "cust_1", "items": [{"sku": "book", "qty": 2, "price_cents": 1500}]}`)
	require.Equal(t, http.StatusCreated, firstRec.Code)
	first := decodeOrderStrict(t, firstRec.Body.Bytes())

	secondRec := postOrder(srv, `{"customer_id": "cust_1", "items": [{"sku": "pen", "qty": 4, "price_cents": 250}, {"sku": "sample", "qty": 1, "price_cents": 0}]}`)
	require.Equal(t, http.StatusCreated, secondRec.Code)
	second := decodeOrderStrict(t, secondRec.Body.Bytes())

	require.NotEqual(t, first.ID, second.ID)

	getFirstRec := getOrder(srv, "/orders/"+first.ID)
	require.Equal(t, http.StatusOK, getFirstRec.Code)
	assert.Equal(t, first, decodeOrderStrict(t, getFirstRec.Body.Bytes()))

	getSecondRec := getOrder(srv, "/orders/"+second.ID)
	require.Equal(t, http.StatusOK, getSecondRec.Code)
	assert.Equal(t, second, decodeOrderStrict(t, getSecondRec.Body.Bytes()))
}

func TestOrder_MaxInt64Total(t *testing.T) {
	t.Parallel()
	srv := initHandler()

	const wantTotal int64 = 9223372036854775807
	postRec := postOrder(srv, `{"customer_id": "cust_max", "items": [{"sku": "pen", "qty": 1, "price_cents": 1}, {"sku": "book", "qty": 2, "price_cents": 4611686018427387903}]}`)
	require.Equal(t, http.StatusCreated, postRec.Code)
	created := decodeOrderStrict(t, postRec.Body.Bytes())
	assert.Equal(t, wantTotal, created.TotalCents)

	getRec := getOrder(srv, "/orders/"+created.ID)
	require.Equal(t, http.StatusOK, getRec.Code)
	got := decodeOrderStrict(t, getRec.Body.Bytes())
	assert.Equal(t, wantTotal, got.TotalCents)
	assert.Equal(t, created, got)
}

func TestOrder_GetNotFound(t *testing.T) {
	t.Parallel()
	srv := initHandler()

	rec := getOrder(srv, "/orders/absd")
	assertErrorContract(t, rec, http.StatusNotFound, "not_found")

	rec = getOrder(srv, "/orders/"+uuid.Nil.String())
	assertErrorContract(t, rec, http.StatusNotFound, "not_found")

	rec = getOrder(srv, "/orders/"+uuid.Must(uuid.NewV7()).String())
	assertErrorContract(t, rec, http.StatusNotFound, "not_found")
}

func TestOrder_ContentType(t *testing.T) {
	t.Parallel()
	srv := initHandler()

	const validBody = `{"customer_id": "cust_1","items": [{"sku": "book", "qty": 2, "price_cents": 1500},{"sku": "pen", "qty": 10, "price_cents": 300}]}`
	testCases := []struct {
		name        string
		contentType string
		wantCode    int
	}{
		{name: "application/json", contentType: "application/json", wantCode: http.StatusCreated},
		{name: "with charset", contentType: "application/json; charset=utf-8", wantCode: http.StatusCreated},
		{name: "uppercase", contentType: "Application/JSON", wantCode: http.StatusCreated},
		{name: "missing header", contentType: "", wantCode: http.StatusBadRequest},
		{name: "text/plain", contentType: "text/plain", wantCode: http.StatusBadRequest},
		{name: "form urlencoded", contentType: "application/x-www-form-urlencoded", wantCode: http.StatusBadRequest},
		{name: "application/json-invalid", contentType: "application/json-invalid", wantCode: http.StatusBadRequest},
		{name: "text/application/json", contentType: "text/application/json", wantCode: http.StatusBadRequest},
		{name: "invalid charset param", contentType: "application/json; charset", wantCode: http.StatusBadRequest},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/orders", strings.NewReader(validBody))
			if tc.contentType != "" {
				req.Header.Set("Content-Type", tc.contentType)
			}
			rec := httptest.NewRecorder()
			srv.ServeHTTP(rec, req)
			if tc.wantCode == http.StatusCreated {
				require.Equal(t, tc.wantCode, rec.Code)
				return
			}
			assertErrorContract(t, rec, tc.wantCode, "bad_request")
		})
	}
}

func TestOrder_BodySizeLimit(t *testing.T) {
	t.Parallel()
	srv := initHandler()

	const (
		limit     = 1 << 20
		validJSON = `{"customer_id": "cust_1", "items": [{"sku": "book", "qty": 1, "price_cents": 1500}]}`
	)

	exactBody := validJSON + strings.Repeat(" ", limit-len(validJSON))
	require.Len(t, exactBody, limit)
	exactRec := postOrder(srv, exactBody)
	require.Equal(t, http.StatusCreated, exactRec.Code)

	overBody := validJSON + strings.Repeat(" ", limit-len(validJSON)+1)
	require.Len(t, overBody, limit+1)
	overRec := postOrder(srv, overBody)
	assertErrorContract(t, overRec, http.StatusBadRequest, "bad_request")
}

func TestOrder_BadJSON(t *testing.T) {
	t.Parallel()
	srv := initHandler()

	testCases := []struct {
		name string
		body string
	}{
		{name: "empty body", body: ``},
		{name: "truncated json", body: `{"customer_id": "cust_1", "items": [`},
		{name: "wrong field type", body: `{"customer_id": "cust_1", "items": [{"sku": "book", "qty": "two", "price_cents": 1500}]}`},
		{name: "number larger than int64", body: `{"customer_id": "cust_1", "items": [{"sku": "book", "qty": 1, "price_cents": 9223372036854775808}]}`},
		{name: "typo in item field", body: `{"customer_id": "cust_1", "items": [{"sku": "book", "qt": 1, "price_cents": 1500}]}`},
		{name: "trailing object", body: `{"customer_id": "cust_1", "items": [{"sku": "book", "qty": 1, "price_cents": 1500}]}{}`},
		{name: "null root", body: `null`},
		{name: "array root", body: `[]`},
		{name: "items contains null", body: `{"customer_id": "cust_1", "items": [null]}`},
		{name: "missing value for price_cents", body: `{"customer_id": "cust_1", "items": [{"sku": "book", "qty": 1, "price_cents":}]}`},
		{name: "missing value for qty", body: `{"customer_id": "cust_1", "items": [{"sku": "book", "qty": , "price_cents": 1500}]}`},
		{name: "missing value for sku", body: `{"customer_id": "cust_1", "items": [{"sku": , "qty": 1, "price_cents": 1500}]}`},
		{name: "missing field price_cents", body: `{"customer_id": "cust_1", "items": [{"sku": "book", "qty": 1}]}`},
		{name: "missing field qty", body: `{"customer_id": "cust_1", "items": [{"sku": "book", "price_cents": 1500}]}`},
		{name: "missing field sku", body: `{"customer_id": "cust_1", "items": [{"qty": 1, "price_cents": 1500}]}`},
		{name: "missing field customer_id", body: `{"items": [{"sku": "book", "qty": 1, "price_cents": 1500}]}`},
		{name: "missing field items", body: `{"customer_id": "cust_1"}`},
		{name: "null items", body: `{"customer_id": "cust_1", "items": null}`},
		{name: "null price_cents", body: `{"customer_id": "cust_1", "items": [{"sku": "book", "qty": 1, "price_cents": null}]}`},
		{name: "null qty", body: `{"customer_id": "cust_1", "items": [{"sku": "book", "qty": null, "price_cents": 1500}]}`},
		{name: "null sku", body: `{"customer_id": "cust_1", "items": [{"sku": null, "qty": 1, "price_cents": 1500}]}`},
		{name: "null customer_id", body: `{"customer_id": null, "items": [{"sku": "book", "qty": 1, "price_cents": 1500}]}`},
		{name: "invalid items type", body: `{"customer_id": "cust_1", "items": "not an array"}`},
		{name: "body exceeds MaxBytesReader limit", body: `{"customer_id": "` + strings.Repeat("a", 2<<20) + `", "items": [{"sku": "book", "qty": 1, "price_cents": 1500}]}`},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			rec := postOrder(srv, tc.body)
			assertErrorContract(t, rec, http.StatusBadRequest, "bad_request")
		})
	}
}

func TestOrder_ValidationError(t *testing.T) {
	t.Parallel()
	srv := initHandler()

	testCases := []struct {
		name string
		body string
	}{
		{name: "empty customer_id", body: `{"customer_id": "", "items": [{"sku": "book", "qty": 1, "price_cents": 1500}]}`},
		{name: "empty customer_id with spaces", body: `{"customer_id": "   ", "items": [{"sku": "book", "qty": 1, "price_cents": 1500}]}`},
		{name: "empty items", body: `{"customer_id": "cust_1", "items": []}`},
		{name: "empty sku", body: `{"customer_id": "cust_1", "items": [{"sku": "", "qty": 1, "price_cents": 1500}]}`},
		{name: "sku with only spaces", body: `{"customer_id": "cust_1", "items": [{"sku": "   ", "qty": 1, "price_cents": 1500}]}`},
		{name: "zero qty", body: `{"customer_id": "cust_1", "items": [{"sku": "book", "qty": 0, "price_cents": 1500}]}`},
		{name: "negative qty", body: `{"customer_id": "cust_1", "items": [{"sku": "book", "qty": -1, "price_cents": 1500}]}`},
		{name: "negative price", body: `{"customer_id": "cust_1", "items": [{"sku": "book", "qty": 1, "price_cents": -100}]}`},
		{name: "int64 total overflow", body: `{"customer_id": "cust_1", "items": [{"sku": "book", "qty": 2, "price_cents": 9223372036854775807}]}`},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			rec := postOrder(srv, tc.body)
			assertErrorContract(t, rec, http.StatusUnprocessableEntity, "validation_error")
		})
	}
}

func TestOrder_RejectUnknownFields(t *testing.T) {
	t.Parallel()
	srv := initHandler()

	testCases := []struct {
		name string
		body string
	}{
		{name: "unknown root field id", body: `{"customer_id": "cust_1", "items": [{"sku": "book", "qty": 1, "price_cents": 1500}], "id": "ord_hacked"}`},
		{name: "unknown root field status", body: `{"customer_id": "cust_1", "items": [{"sku": "book", "qty": 1, "price_cents": 1500}], "status": "paid"}`},
		{name: "unknown root field total_cents", body: `{"customer_id": "cust_1", "items": [{"sku": "book", "qty": 1, "price_cents": 1500}], "total_cents": 1}`},
		{name: "unknown root field created_at", body: `{"customer_id": "cust_1", "items": [{"sku": "book", "qty": 1, "price_cents": 1500}], "created_at": "2000-01-01T00:00:00Z"}`},
		{name: "unknown root field asd", body: `{"customer_id": "cust_1", "items": [{"sku": "book", "qty": 1, "price_cents": 1500}], "asd": "1234"}`},
		{name: "unknown field in first item", body: `{"customer_id": "cust_1", "items": [{"sku": "book", "qty": 1, "price_cents": 1500, "extra": 123}]}`},
		{name: "unknown field in second item", body: `{"customer_id": "cust_1", "items": [{"sku": "book", "qty": 1, "price_cents": 1500}, {"sku": "pen", "qty": 2, "price_cents": 100, "extra": 123}]}`},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			rec := postOrder(srv, tc.body)
			assertErrorContract(t, rec, http.StatusBadRequest, "bad_request")
		})
	}
}

func TestOrder_InternalAndWrappedErrors(t *testing.T) {
	t.Parallel()
	const secretErr = "secret-db-password-leak"

	t.Run("post repository error returns 500 without details", func(t *testing.T) {
		srv := initHandlerWithRepo(&failingRepository{saveErr: errors.New(secretErr)})
		rec := postOrder(srv, `{"customer_id": "cust_1", "items": [{"sku": "book", "qty": 1, "price_cents": 1500}]}`)
		assertErrorContract(t, rec, http.StatusInternalServerError, "internal_error")
		assert.NotContains(t, rec.Body.String(), secretErr)
	})

	t.Run("get repository error returns 500 without details", func(t *testing.T) {
		srv := initHandlerWithRepo(&failingRepository{getErr: errors.New(secretErr)})
		rec := getOrder(srv, "/orders/"+uuid.Must(uuid.NewV7()).String())
		assertErrorContract(t, rec, http.StatusInternalServerError, "internal_error")
		assert.NotContains(t, rec.Body.String(), secretErr)
	})

	t.Run("get wrapped ErrNotFound stays 404", func(t *testing.T) {
		srv := initHandlerWithRepo(&failingRepository{getErr: fmt.Errorf("lookup failed: %w", orderModel.ErrNotFound)})
		rec := getOrder(srv, "/orders/"+uuid.Must(uuid.NewV7()).String())
		assertErrorContract(t, rec, http.StatusNotFound, "not_found")
	})
}

func TestOrder_Concurrent(t *testing.T) {
	t.Parallel()
	srv := initHandler()

	const (
		goroutines = 16
		iterations = 50
	)

	var wg sync.WaitGroup
	ids := make([]string, goroutines*iterations)

	for g := range goroutines {
		workerID := g
		wg.Go(func() {
			for i := range iterations {
				customerID := fmt.Sprintf("cust_%d_%d", workerID, i)
				payload := fmt.Sprintf(`{"customer_id": %q, "items": [{"sku": "book", "qty": 1, "price_cents": 1000}]}`, customerID)
				postRec := postOrder(srv, payload)
				if postRec.Code != http.StatusCreated {
					t.Errorf("POST status = %d, ожидался 201", postRec.Code)
					return
				}

				created, err := decodeOrderStrictErr(postRec.Body.Bytes())
				if err != nil {
					t.Errorf("ошибка декодирования POST: %v", err)
					return
				}
				if created.ID == "" {
					t.Errorf("пустой ID для %s", customerID)
					return
				}
				if postRec.Header().Get("Location") != "/orders/"+created.ID {
					t.Errorf("Location = %q, ожидался /orders/%s", postRec.Header().Get("Location"), created.ID)
					return
				}
				if created.CustomerID != customerID || created.TotalCents != 1000 || len(created.Items) != 1 {
					t.Errorf("неожиданный POST ответ для %s: %+v", customerID, created)
					return
				}
				ids[workerID*iterations+i] = created.ID

				getRec := getOrder(srv, "/orders/"+created.ID)
				if getRec.Code != http.StatusOK {
					t.Errorf("GET status = %d, ожидался 200", getRec.Code)
					return
				}
				got, err := decodeOrderStrictErr(getRec.Body.Bytes())
				if err != nil {
					t.Errorf("ошибка декодирования GET: %v", err)
					return
				}
				if !assert.ObjectsAreEqual(created, got) {
					t.Errorf("GET ответ не совпадает с POST: got %+v, want %+v", got, created)
					return
				}
			}
		})
	}
	wg.Wait()

	seen := make(map[string]struct{}, len(ids))
	for i, id := range ids {
		if _, ok := seen[id]; ok {
			t.Errorf("duplicate id #%d: %s", i, id)
			continue
		}
		seen[id] = struct{}{}
	}
}

type orderItemDTO struct {
	SKU        string `json:"sku"`
	Qty        int    `json:"qty"`
	PriceCents int64  `json:"price_cents"`
}

type orderResponseDTO struct {
	ID         string         `json:"id"`
	CustomerID string         `json:"customer_id"`
	Status     string         `json:"status"`
	TotalCents int64          `json:"total_cents"`
	CreatedAt  string         `json:"created_at"`
	Items      []orderItemDTO `json:"items"`
}

type errorResponseDTO struct {
	Error struct {
		Code      string `json:"code"`
		Message   string `json:"message"`
		RequestID string `json:"request_id"`
	} `json:"error"`
}

type failingRepository struct {
	saveErr error
	getErr  error
}

func (f *failingRepository) SaveOrder(context.Context, orderModel.Order) error {
	return f.saveErr
}

func (f *failingRepository) GetOrder(context.Context, uuid.UUID) (orderModel.Order, error) {
	return orderModel.Order{}, f.getErr
}

func decodeOrderStrict(t *testing.T, body []byte) orderResponseDTO {
	t.Helper()
	got, err := decodeOrderStrictErr(body)
	require.NoError(t, err, "тело ответа: %s", string(body))
	return got
}

func decodeOrderStrictErr(body []byte) (orderResponseDTO, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()

	var got orderResponseDTO
	if err := dec.Decode(&got); err != nil {
		return orderResponseDTO{}, err
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return orderResponseDTO{}, fmt.Errorf("лишние данные после JSON: %w", err)
	}
	return got, nil
}

func assertErrorContract(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int, wantErrCode string) {
	t.Helper()
	require.Equal(t, wantStatus, rec.Code, "тело ответа: %s", rec.Body.String())
	require.Equal(t, "application/json; charset=utf-8", rec.Header().Get("Content-Type"))
	assert.Empty(t, rec.Header().Get("Location"))

	headerReqID := rec.Header().Get(requestid.Header)
	require.NotEmpty(t, headerReqID, "заголовок %s не должен быть пустым", requestid.Header)

	dec := json.NewDecoder(bytes.NewReader(rec.Body.Bytes()))
	dec.DisallowUnknownFields()

	var errResp errorResponseDTO
	require.NoError(t, dec.Decode(&errResp), "ошибка должна соответствовать единому JSON-контракту")
	require.ErrorIs(t, dec.Decode(&struct{}{}), io.EOF, "после JSON-ошибки не должно быть лишних данных")
	assert.Equal(t, wantErrCode, errResp.Error.Code)
	assert.NotEmpty(t, errResp.Error.Message)
	assert.Equal(t, headerReqID, errResp.Error.RequestID)
}

func postOrder(srv http.Handler, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/orders", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	return rec
}

func getOrder(srv http.Handler, url string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, url, nil)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	return rec
}

func initHandler() http.Handler {
	return initHandlerWithRepo(repository.NewRepository())
}

func initHandlerWithRepo(repo orderServices.Repository) http.Handler {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	service := orderServices.NewService(repo, logger)
	return internal.InitRoutes(logger, healthController.NewController(), orderController.NewController(service))
}

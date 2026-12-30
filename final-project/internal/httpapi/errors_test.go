package httpapi

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"lesson8/httpserver/internal/domain"
)

func TestServiceErrorContract(t *testing.T) {
	cases := []struct {
		name    string
		err     error
		status  int
		message string
		code    string
	}{
		{
			name:    "wrapped field validation",
			err:     fmt.Errorf("private operation details: %w", &domain.ValidationError{Field: "items[0].price", Message: "must be positive"}),
			status:  http.StatusBadRequest,
			message: "items[0].price: must be positive",
			code:    codeValidation,
		},
		{"wrapped invalid input", fmt.Errorf("private details: %w", domain.ErrInvalidInput), http.StatusBadRequest, "invalid order data", codeValidation},
		{"wrapped missing order", fmt.Errorf("storage: %w", domain.ErrOrderNotFound), http.StatusNotFound, "order not found", codeOrderNotFound},
		{"wrapped transition", fmt.Errorf("operation: %w", domain.ErrInvalidStatusTransition), http.StatusConflict, "status transition is not allowed", codeStatusTransition},
		{"missing user", domain.ErrNotFound, http.StatusNotFound, "user not found", codeNotFound},
		{"unexpected error", errors.New("private storage details"), http.StatusInternalServerError, "internal server error", codeInternal},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
			h := requestID(logger, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				serviceError(w, r, tc.err)
			}))
			response := request(t, h, http.MethodGet, "/", "", tc.status)
			body := decodeResponse[errorResponse](t, response)
			require.Equal(t, errorResponse{Error: tc.message, Code: tc.code}, body)
		})
	}
}

func TestRoutingErrorContract(t *testing.T) {
	h := NewHandler(nil, nil, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	cases := []struct {
		method string
		path   string
		status int
		code   string
	}{
		{http.MethodGet, "/missing", http.StatusNotFound, codeNotFound},
		{http.MethodPost, "/health", http.StatusMethodNotAllowed, codeMethodNotAllowed},
	}
	for _, tc := range cases {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			response := request(t, h, tc.method, tc.path, "", tc.status)
			require.Equal(t, tc.code, decodeResponse[errorResponse](t, response).Code)
			if tc.status == http.StatusMethodNotAllowed {
				require.Contains(t, response.Header().Get("Allow"), http.MethodGet)
			}
		})
	}
	response := request(t, h, http.MethodGet, "/health", "", http.StatusOK)
	require.JSONEq(t, `{"status":"ok"}`, response.Body.String())
}

func TestJSONBodyLimitIncludesTrailingData(t *testing.T) {
	h := newOrderTestHandler()
	body := `{"items":[{"name":"a","quantity":1,"price":1}]}`
	response := request(t, h, http.MethodPost, "/api/v1/orders", " \n"+body+"\n ", http.StatusCreated)
	require.Equal(t, int64(1), decodeResponse[domain.Order](t, response).TotalPrice)
	// Лимит размера действует и при чтении данных после первого корректного объекта.
	oversized := body + strings.Repeat(" ", maxRequestBodyBytes)
	request(t, h, http.MethodPost, "/api/v1/orders", oversized, http.StatusBadRequest)
}

func TestRecoveryAbortsCommittedResponse(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	h := requestID(logger, logRequest(recoverPanic(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("partial response"))
		panic("private details")
	}))))
	response := httptest.NewRecorder()
	require.PanicsWithValue(t, http.ErrAbortHandler, func() {
		h.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/", nil))
	})
	require.Equal(t, "partial response", response.Body.String())
}

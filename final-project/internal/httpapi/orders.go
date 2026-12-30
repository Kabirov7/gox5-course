package httpapi

import (
	"context"
	"net/http"

	"lesson8/httpserver/internal/domain"
)

type OrderService interface {
	Create(context.Context, domain.CreateOrder) (domain.Order, error)
	Get(context.Context, string) (domain.Order, error)
	List(context.Context) ([]domain.Order, error)
	ChangeStatus(context.Context, string, domain.Status) (domain.Order, error)
	History(context.Context, string) ([]domain.StatusChange, error)
}

type orderHandler struct {
	orders OrderService
}

type changeStatusRequest struct {
	Status domain.Status `json:"status"`
}

func registerOrders(mux *http.ServeMux, orders OrderService) {
	h := &orderHandler{orders: orders}
	mux.HandleFunc("POST /api/v1/orders", h.create)
	mux.HandleFunc("GET /api/v1/orders", h.list)
	mux.HandleFunc("GET /api/v1/orders/{id}", h.get)
	mux.HandleFunc("PATCH /api/v1/orders/{id}/status", h.changeStatus)
	mux.HandleFunc("GET /api/v1/orders/{id}/history", h.history)
}

func (h *orderHandler) create(w http.ResponseWriter, r *http.Request) {
	input, err := decodeJSON[domain.CreateOrder](w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error(), codeInvalidJSON)
		return
	}
	order, err := h.orders.Create(r.Context(), input)
	if err != nil {
		serviceError(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/orders/"+order.ID)
	writeJSON(w, http.StatusCreated, order)
}

func (h *orderHandler) list(w http.ResponseWriter, r *http.Request) {
	orders, err := h.orders.List(r.Context())
	if err != nil {
		serviceError(w, r, err)
		return
	}
	if orders == nil {
		orders = []domain.Order{}
	}
	writeJSON(w, http.StatusOK, orders)
}

func (h *orderHandler) get(w http.ResponseWriter, r *http.Request) {
	order, err := h.orders.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		serviceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, order)
}

func (h *orderHandler) changeStatus(w http.ResponseWriter, r *http.Request) {
	input, err := decodeJSON[changeStatusRequest](w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error(), codeInvalidJSON)
		return
	}
	order, err := h.orders.ChangeStatus(r.Context(), r.PathValue("id"), input.Status)
	if err != nil {
		serviceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, order)
}

func (h *orderHandler) history(w http.ResponseWriter, r *http.Request) {
	history, err := h.orders.History(r.Context(), r.PathValue("id"))
	if err != nil {
		serviceError(w, r, err)
		return
	}
	if history == nil {
		history = []domain.StatusChange{}
	}
	writeJSON(w, http.StatusOK, history)
}

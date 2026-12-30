package httpapi

import (
	"context"
	"io"
	"net/http"

	"lesson8/httpserver/internal/domain"
)

type UserService interface {
	List(context.Context) ([]domain.User, error)
	Get(context.Context, string) (domain.User, error)
	Create(context.Context, domain.UserInput) (domain.User, error)
	Update(context.Context, string, domain.UserInput) (domain.User, error)
	Delete(context.Context, string) error
}

type userHandler struct {
	users UserService
}

func registerUsers(mux *http.ServeMux, users UserService) {
	h := &userHandler{users: users}
	mux.HandleFunc("GET /healthz", h.health)
	mux.HandleFunc("POST /users", h.create)
	mux.HandleFunc("GET /users", h.list)
	mux.HandleFunc("GET /users/{user_id}", h.get)
	mux.HandleFunc("PUT /users/{user_id}", h.update)
	mux.HandleFunc("DELETE /users/{user_id}", h.delete)
}

func (h *userHandler) health(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, "ok")
}

func (h *userHandler) create(w http.ResponseWriter, r *http.Request) {
	input, err := decodeJSON[domain.UserInput](w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error(), codeValidation)
		return
	}
	user, err := h.users.Create(r.Context(), input)
	if err != nil {
		serviceError(w, r, err)
		return
	}
	writeJSON(
		w, http.StatusOK, struct {
			ID string `json:"id"`
		}{ID: user.ID},
	)
}

func (h *userHandler) list(w http.ResponseWriter, r *http.Request) {
	users, err := h.users.List(r.Context())
	if err != nil {
		serviceError(w, r, err)
		return
	}
	if users == nil {
		users = []domain.User{}
	}
	writeJSON(w, http.StatusOK, users)
}

func (h *userHandler) get(w http.ResponseWriter, r *http.Request) {
	user, err := h.users.Get(r.Context(), r.PathValue("user_id"))
	if err != nil {
		serviceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, user)
}

func (h *userHandler) update(w http.ResponseWriter, r *http.Request) {
	input, err := decodeJSON[domain.UserInput](w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error(), codeValidation)
		return
	}
	user, err := h.users.Update(r.Context(), r.PathValue("user_id"), input)
	if err != nil {
		serviceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, user)
}

func (h *userHandler) delete(w http.ResponseWriter, r *http.Request) {
	if err := h.users.Delete(r.Context(), r.PathValue("user_id")); err != nil {
		serviceError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

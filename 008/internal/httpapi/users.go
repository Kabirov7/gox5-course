package httpapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"

	"lesson8/httpserver/internal/domain"
	"lesson8/httpserver/internal/uuidv7"
)

type UserService interface {
	Get(context.Context) ([]domain.User, error)
	GetByID(context.Context, string) (domain.User, error)
	Create(context.Context, string, domain.CreateUser) (domain.User, error)
	Update(context.Context, string, domain.User) error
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
	input, err := decodeUser(w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error(), codeValidation)
		return
	}
	id, err := uuidv7.New()
	if err != nil {
		serviceError(w, r, err)
		return
	}
	user, err := h.users.Create(r.Context(), id, input)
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
	users, err := h.users.Get(r.Context())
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
	user, err := h.users.GetByID(r.Context(), r.PathValue("user_id"))
	if err != nil {
		serviceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, user)
}

func (h *userHandler) update(w http.ResponseWriter, r *http.Request) {
	input, err := decodeUser(w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error(), codeValidation)
		return
	}
	id := r.PathValue("user_id")
	user := domain.User{
		ID:   id,
		Name: input.Name,
		Age:  input.Age,
	}
	if err := h.users.Update(r.Context(), id, user); err != nil {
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

func decodeUser(w http.ResponseWriter, r *http.Request) (domain.CreateUser, error) {
	type userRequest struct {
		Name *string `json:"name"`
		Age  *int    `json:"age"`
	}
	input, err := decodeJSON[userRequest](w, r)
	if err != nil {
		return domain.CreateUser{}, err
	}
	if input.Name == nil || strings.TrimSpace(*input.Name) == "" {
		return domain.CreateUser{}, errors.New("name is required and must not be blank")
	}
	if input.Age == nil {
		return domain.CreateUser{}, errors.New("age is required")
	}
	if *input.Age < 0 {
		return domain.CreateUser{}, errors.New("age must be non-negative")
	}
	return domain.CreateUser{
		Name: strings.TrimSpace(*input.Name),
		Age:  *input.Age,
	}, nil
}

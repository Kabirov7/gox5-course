package httpapi

import (
	"errors"
	"net/http"

	"lesson8/httpserver/internal/domain"
)

const (
	codeInvalidJSON      = "INVALID_JSON"
	codeValidation       = "VALIDATION_ERROR"
	codeOrderNotFound    = "ORDER_NOT_FOUND"
	codeNotFound         = "NOT_FOUND"
	codeMethodNotAllowed = "METHOD_NOT_ALLOWED"
	codeStatusTransition = "INVALID_STATUS_TRANSITION"
	codeInternal         = "INTERNAL_ERROR"
)

type errorResponse struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

func serviceError(w http.ResponseWriter, r *http.Request, err error) {
	var validation *domain.ValidationError
	switch {
	case errors.As(err, &validation):
		writeError(w, http.StatusBadRequest, validation.Error(), codeValidation)
	case errors.Is(err, domain.ErrInvalidInput):
		writeError(w, http.StatusBadRequest, domain.ErrInvalidInput.Error(), codeValidation)
	case errors.Is(err, domain.ErrOrderNotFound):
		writeError(w, http.StatusNotFound, "order not found", codeOrderNotFound)
	case errors.Is(err, domain.ErrInvalidStatusTransition):
		writeError(w, http.StatusConflict, "status transition is not allowed", codeStatusTransition)
	case errors.Is(err, domain.ErrNotFound):
		writeError(w, http.StatusNotFound, "user not found", codeNotFound)
	default:
		Logger(r.Context()).ErrorContext(r.Context(), "request failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error", codeInternal)
	}
}

func writeError(w http.ResponseWriter, status int, message, code string) {
	writeJSON(w, status, errorResponse{Error: message, Code: code})
}

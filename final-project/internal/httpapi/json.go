package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

const maxRequestBodyBytes = 1 << 20

// decodeJSON принимает один JSON-объект. Тип T должен быть структурой запроса.
// Декодирование в *T позволяет отличить null от пустого объекта за один проход.
func decodeJSON[T any](w http.ResponseWriter, r *http.Request) (T, error) {
	var zero T
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var input *T
	if err := decoder.Decode(&input); err != nil {
		return zero, errors.New("body must contain a valid JSON object with known fields and correct types (maximum 1 MiB)")
	}
	if input == nil {
		return zero, errors.New("body must be a non-null JSON object")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return zero, errors.New("body must contain exactly one JSON object (maximum 1 MiB)")
	}
	return *input, nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

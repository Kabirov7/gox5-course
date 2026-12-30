package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"runtime/debug"
	"time"

	"lesson8/httpserver/internal/uuidv7"
)

type loggerKey struct{}

// Logger возвращает логгер запроса с полем request_id.
func Logger(ctx context.Context) *slog.Logger {
	if logger, ok := ctx.Value(loggerKey{}).(*slog.Logger); ok {
		return logger
	}
	return slog.Default()
}

func requestID(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, err := uuidv7.New()
		if err != nil {
			logger.ErrorContext(r.Context(), "generate request ID", "error", err)
			writeError(w, http.StatusInternalServerError, "internal server error", codeInternal)
			return
		}
		w.Header().Set("X-Request-ID", id)
		ctx := context.WithValue(r.Context(), loggerKey{}, logger.With("request_id", id))
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

type responseWriter struct {
	http.ResponseWriter
	status int
}

func (w *responseWriter) WriteHeader(status int) {
	// Промежуточные ответы 1xx оставляют возможность отправить итоговый статус.
	if status >= 100 && status < 200 {
		w.ResponseWriter.WriteHeader(status)
		return
	}
	if w.status != 0 {
		return
	}
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (w *responseWriter) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(data)
}

func (w *responseWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func logRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		recorder := &responseWriter{ResponseWriter: w}
		defer func() {
			duration := time.Since(start)
			status := recorder.status
			if status == 0 {
				status = http.StatusOK
			}
			Logger(r.Context()).InfoContext(r.Context(), "http request",
				"method", r.Method, "path", r.URL.Path, "status", status,
				"duration", duration.String(),
				"duration_ms", float64(duration)/float64(time.Millisecond))
		}()
		next.ServeHTTP(recorder, r)
	})
}

func recoverPanic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if value := recover(); value != nil {
				if value == http.ErrAbortHandler {
					panic(value)
				}
				Logger(r.Context()).ErrorContext(r.Context(), "panic recovered",
					"panic", value, "stack", string(debug.Stack()))
				if recorder, ok := w.(*responseWriter); !ok || recorder.status == 0 {
					writeError(w, http.StatusInternalServerError, "internal server error", codeInternal)
					return
				}
				// Заголовки уже отправлены, поэтому изменить статус на 500 невозможно.
				// net/http закроет соединение, чтобы клиент обнаружил обрыв ответа.
				panic(http.ErrAbortHandler)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

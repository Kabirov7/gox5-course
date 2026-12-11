package httpapi

import (
	"log/slog"
	"net/http"
)

// NewHandler assembles routes and request middleware. A nil service disables
// that resource's routes. Health and API documentation are always available.
func NewHandler(users UserService, orders OrderService, logger *slog.Logger) http.Handler {
	if logger == nil {
		logger = slog.Default()
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", health)
	if users != nil {
		registerUsers(mux, users)
	}
	if orders != nil {
		registerOrders(mux, orders)
	}
	registerDocs(mux)
	return requestID(logger, logRequest(recoverPanic(jsonRoutingErrors(mux))))
}

func health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(
		w, http.StatusOK, struct {
			Status string `json:"status"`
		}{Status: "ok"},
	)
}

// Preserve ServeMux's matching, redirects, and Allow header while converting
// its unmatched-route responses to the API's JSON error contract.
func jsonRoutingErrors(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			_, pattern := mux.Handler(r)
			if pattern == "" {
				mux.ServeHTTP(&routingErrorWriter{ResponseWriter: w}, r)
				return
			}
			mux.ServeHTTP(w, r)
		},
	)
}

type routingErrorWriter struct {
	http.ResponseWriter
	replaced bool
}

func (w *routingErrorWriter) WriteHeader(status int) {
	if status == http.StatusNotFound || status == http.StatusMethodNotAllowed {
		code := codeNotFound
		if status == http.StatusMethodNotAllowed {
			code = codeMethodNotAllowed
		}
		w.replaced = true
		writeError(w.ResponseWriter, status, http.StatusText(status), code)
		return
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *routingErrorWriter) Write(body []byte) (int, error) {
	if w.replaced {
		return len(body), nil
	}
	return w.ResponseWriter.Write(body)
}

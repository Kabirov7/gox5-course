package httpapi

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"lesson8/httpserver/internal/domain"
	"lesson8/httpserver/internal/repository"
	"lesson8/httpserver/internal/service"
	"lesson8/httpserver/internal/users"
)

func newOrderTestHandler() http.Handler {
	return NewHandler(users.NewService(), service.NewOrders(repository.NewMemory()), slog.New(slog.NewJSONHandler(io.Discard, nil)))
}

func TestOrderHTTPFlow(t *testing.T) {
	h := newOrderTestHandler()
	request(t, h, "GET", "/health", "", 200)
	require.JSONEq(t, `[]`, request(t, h, "GET", "/api/v1/orders", "", 200).Body.String())
	created := request(t, h, "POST", "/api/v1/orders", `{"items":[{"name":" Keyboard ","quantity":2,"price":500000}]}`, 201)
	o := decodeResponse[domain.Order](t, created)
	require.True(t, uuidV7Pattern.MatchString(o.ID))
	require.Equal(t, int64(1000000), o.TotalPrice)
	require.Equal(t, "Keyboard", o.Items[0].Name)
	require.Len(t, o.History, 1)
	path := "/api/v1/orders/" + o.ID
	require.Equal(t, path, created.Header().Get("Location"))
	require.Equal(t, o, decodeResponse[domain.Order](t, request(t, h, "GET", path, "", 200)))
	list := decodeResponse[[]domain.Order](t, request(t, h, "GET", "/api/v1/orders", "", 200))
	require.Equal(t, []domain.Order{o}, list)
	for _, status := range []string{"processing", "completed"} {
		o = decodeResponse[domain.Order](t, request(t, h, "PATCH", path+"/status", `{"status":"`+status+`"}`, 200))
		require.Equal(t, domain.Status(status), o.Status)
	}
	history := decodeResponse[[]domain.StatusChange](t, request(t, h, "GET", path+"/history", "", 200))
	require.Equal(t, o.History, history)
	require.Len(t, history, 3)
	errBody := decodeResponse[map[string]string](t, request(t, h, "PATCH", path+"/status", `{"status":"cancelled"}`, 409))
	require.Equal(t, "INVALID_STATUS_TRANSITION", errBody["code"])
	require.Equal(t, o, decodeResponse[domain.Order](t, request(t, h, "GET", path, "", 200)))
	for _, suffix := range []string{"", "/history", "/status"} {
		method, body := "GET", ""
		if suffix == "/status" {
			method, body = "PATCH", `{"status":"processing"}`
		}
		e := decodeResponse[map[string]string](t, request(t, h, method, "/api/v1/orders/missing"+suffix, body, 404))
		require.Equal(t, "ORDER_NOT_FOUND", e["code"])
	}
}

func TestOrderInvalidJSON(t *testing.T) {
	cases := []string{"", `null`, `[]`, `42`, `{`, `{} {}`, `{} !`, `{"items":null}`, `{"items":[]}`, `{"items":[null]}`,
		`{"items":[{"name":"a","quantity":1.5,"price":1}]}`,
		`{"items":[{"name":"a","quantity":1,"price":9223372036854775808}]}`,
		`{"items":[{"name":"a","quantity":1,"price":1,"extra":true}]}`,
		`{"items":[{"name":"a","quantity":1,"price":1}],"status":"completed"}`,
		`{"items":[{"name":"` + strings.Repeat("a", 1<<20) + `","quantity":1,"price":1}]}`}
	for _, body := range cases {
		t.Run(body[:min(len(body), 60)], func(t *testing.T) {
			h := newOrderTestHandler()
			e := decodeResponse[map[string]string](t, request(t, h, "POST", "/api/v1/orders", body, 400))
			require.NotEmpty(t, e["error"])
			require.NotEmpty(t, e["code"])
			require.JSONEq(t, `[]`, request(t, h, "GET", "/api/v1/orders", "", 200).Body.String())
		})
	}
	for _, body := range []string{`null`, `{}`, `{"status":null}`, `{"status":12}`, `{"status":"unknown"}`, `{"status":"new","extra":1}`} {
		request(t, newOrderTestHandler(), "PATCH", "/api/v1/orders/id/status", body, 400)
	}
}

type failingOrders struct {
	OrderService
	panics bool
}

func (f failingOrders) List(context.Context) ([]domain.Order, error) {
	if f.panics {
		panic("private storage details")
	}
	return nil, errors.New("private storage details")
}

func TestOrderInternalErrors(t *testing.T) {
	for _, panics := range []bool{false, true} {
		h := NewHandler(users.NewService(), failingOrders{panics: panics}, slog.New(slog.NewJSONHandler(io.Discard, nil)))
		r := request(t, h, "GET", "/api/v1/orders", "", 500)
		require.JSONEq(t, `{"error":"internal server error","code":"INTERNAL_ERROR"}`, r.Body.String())
		request(t, h, "GET", "/health", "", 200)
	}
}

func TestDocumentation(t *testing.T) {
	h := newOrderTestHandler()
	ui := request(t, h, "GET", "/swagger/", "", 200)
	require.Contains(t, ui.Body.String(), "SwaggerUIBundle")
	spec := request(t, h, "GET", "/openapi.yaml", "", 200)
	var doc struct {
		OpenAPI    string                    `yaml:"openapi"`
		Paths      map[string]map[string]any `yaml:"paths"`
		Components map[string]any            `yaml:"components"`
	}
	require.NoError(t, yaml.Unmarshal(spec.Body.Bytes(), &doc))
	require.Equal(t, "3.0.3", doc.OpenAPI)
	for path, methods := range map[string][]string{"/health": {"get"}, "/api/v1/orders": {"get", "post"}, "/api/v1/orders/{id}": {"get"}, "/api/v1/orders/{id}/status": {"patch"}, "/api/v1/orders/{id}/history": {"get"}} {
		for _, method := range methods {
			require.Contains(t, doc.Paths[path], method)
		}
	}
}

package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"lesson8/httpserver/internal/domain"
	"lesson8/httpserver/internal/httpapi"
	"lesson8/httpserver/internal/repository/postgres"
	"lesson8/httpserver/internal/service"
	"lesson8/httpserver/internal/uuidv7"
)

func testDatabase(t *testing.T) (context.Context, *pgxpool.Config) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL to run PostgreSQL integration tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	t.Cleanup(cancel)
	admin, err := pgxpool.New(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(admin.Close)
	id, err := uuidv7.New()
	require.NoError(t, err)
	schema := "test_" + strings.ReplaceAll(id, "-", "")
	quoted := pgx.Identifier{schema}.Sanitize()
	_, err = admin.Exec(ctx, "CREATE SCHEMA "+quoted)
	require.NoError(t, err)
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, err := admin.Exec(cleanup, "DROP SCHEMA "+quoted+" CASCADE")
		require.NoError(t, err)
	})

	config := admin.Config()
	config.ConnConfig.RuntimeParams["search_path"] = schema
	return ctx, config
}

func openDatabase(t *testing.T, ctx context.Context, config *pgxpool.Config) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.NewWithConfig(ctx, config)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	require.NoError(t, postgres.Migrate(ctx, pool))
	return pool
}

func request(t *testing.T, server *httptest.Server, method, path, body string, status int) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, server.URL+path, strings.NewReader(body))
	require.NoError(t, err)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	client := *server.Client()
	client.Timeout = 5 * time.Second
	res, err := client.Do(req)
	require.NoError(t, err)
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	require.Equal(t, status, res.StatusCode, "%s %s: %s", method, path, data)
	require.NotEmpty(t, res.Header.Get("X-Request-ID"))
	return res, data
}

func TestHTTPPersistence(t *testing.T) {
	ctx, config := testDatabase(t)
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	start := func(pool *pgxpool.Pool) *httptest.Server {
		server := httptest.NewServer(httpapi.NewHandler(service.NewUsers(postgres.NewUsers(pool)), service.NewOrders(postgres.NewOrders(pool)), logger))
		t.Cleanup(server.Close)
		return server
	}
	pool := openDatabase(t, ctx, config)
	server := start(pool)

	const orders = "/api/v1/orders"
	_, body := request(t, server, "GET", orders, "", 200)
	require.JSONEq(t, "[]", string(body))
	res, body := request(t, server, "POST", orders, `{"items":[{"name":" a\u0000b ","quantity":2,"price":5}]}`, 201)
	path := res.Header.Get("Location")
	require.True(t, strings.HasPrefix(path, orders+"/"))
	var created domain.Order
	require.NoError(t, json.Unmarshal(body, &created))
	require.Equal(t, int64(10), created.TotalPrice)
	require.Equal(t, "a\x00b", created.Items[0].Name)

	_, body = request(t, server, "PATCH", path+"/status", `{"status":"processing"}`, 200)
	updated := string(body)
	_, body = request(t, server, "PATCH", path+"/status", `{"status":"processing"}`, 409)
	require.JSONEq(t, `{"error":"status transition is not allowed","code":"INVALID_STATUS_TRANSITION"}`, string(body))
	_, body = request(t, server, "POST", "/users", `{"name":"Alice","age":30}`, 200)
	var user domain.User
	require.NoError(t, json.Unmarshal(body, &user))
	require.NotEmpty(t, user.ID)

	server.Close()
	pool.Close()
	server = start(openDatabase(t, ctx, config))

	_, body = request(t, server, "GET", path, "", 200)
	require.JSONEq(t, updated, string(body))
	_, body = request(t, server, "GET", path+"/history", "", 200)
	var history []domain.StatusChange
	require.NoError(t, json.Unmarshal(body, &history))
	require.Len(t, history, 2)
	require.Equal(t, created.History[0], history[0])
	require.Equal(t, domain.StatusProcessing, history[1].Status)
	request(t, server, "GET", orders+"/not-a-uuid", "", 404)

	userPath := "/users/" + user.ID
	_, body = request(t, server, "GET", userPath, "", 200)
	require.NoError(t, json.Unmarshal(body, &user))
	require.Equal(t, "Alice", user.Name)
	request(t, server, "PUT", userPath, `{"name":"Bob","age":31}`, 200)
	request(t, server, "DELETE", userPath, "", 204)
	request(t, server, "GET", userPath, "", 404)
}

func TestOrderTransactions(t *testing.T) {
	ctx, config := testDatabase(t)
	pool := openDatabase(t, ctx, config)
	store := postgres.NewOrders(pool)
	orders := service.NewOrders(store)
	input := domain.CreateOrder{Items: []domain.Item{{Name: "item", Quantity: 1, Price: 1}}}
	order, err := orders.Create(ctx, input)
	require.NoError(t, err)

	broken := order.Clone()
	broken.ID += "-rollback"
	broken.History[0].Status = "invalid"
	require.Error(t, store.Create(ctx, broken))
	_, err = store.Get(ctx, broken.ID)
	require.ErrorIs(t, err, domain.ErrOrderNotFound)

	_, err = store.Update(ctx, order.ID, func(order *domain.Order) error {
		order.Status = domain.StatusProcessing
		order.History = append(order.History, domain.StatusChange{Status: "invalid", ChangedAt: order.CreatedAt})
		return nil
	})
	require.Error(t, err)
	current, err := store.Get(ctx, order.ID)
	require.NoError(t, err)
	require.Equal(t, order, current)

	cancelled, cancel := context.WithCancel(ctx)
	defer cancel()
	_, err = store.Update(cancelled, order.ID, func(order *domain.Order) error {
		order.Status = domain.StatusCancelled
		order.History = append(order.History, domain.StatusChange{Status: order.Status, ChangedAt: order.CreatedAt})
		cancel()
		return nil
	})
	require.ErrorIs(t, err, context.Canceled)
	current, err = store.Get(ctx, order.ID)
	require.NoError(t, err)
	require.Equal(t, order, current)

	_, err = orders.ChangeStatus(ctx, order.ID, domain.StatusProcessing)
	require.NoError(t, err)
	results := make(chan error, 2)
	start := make(chan struct{})
	for _, status := range []domain.Status{domain.StatusCompleted, domain.StatusCancelled} {
		go func(status domain.Status) {
			<-start
			_, err := orders.ChangeStatus(ctx, order.ID, status)
			results <- err
		}(status)
	}
	close(start)
	first, second := <-results, <-results
	if first != nil {
		first, second = second, first
	}
	require.NoError(t, first)
	require.True(t, errors.Is(second, domain.ErrInvalidStatusTransition), "%v", second)
	current, err = store.Get(ctx, order.ID)
	require.NoError(t, err)
	require.Len(t, current.History, 3)
	require.Equal(t, domain.StatusProcessing, current.History[1].Status)
	require.Equal(t, current.Status, current.History[2].Status)
}

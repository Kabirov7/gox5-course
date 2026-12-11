package repository_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"lesson8/httpserver/internal/domain"
	"lesson8/httpserver/internal/repository"
	"lesson8/httpserver/internal/service"
)

func TestConcurrentStatusUpdates(t *testing.T) {
	s := service.NewOrders(repository.NewMemory())
	ctx := context.Background()
	o, err := s.Create(ctx, domain.CreateOrder{Items: []domain.Item{{Name: "a", Quantity: 1, Price: 1}}})
	require.NoError(t, err)
	var success, conflict, unexpected atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.ChangeStatus(ctx, o.ID, domain.StatusProcessing)
			switch {
			case err == nil:
				success.Add(1)
			case errors.Is(err, domain.ErrInvalidStatusTransition):
				conflict.Add(1)
			default:
				unexpected.Add(1)
			}
		}()
	}
	wg.Wait()
	require.Equal(t, int32(1), success.Load())
	require.Equal(t, int32(31), conflict.Load())
	require.Zero(t, unexpected.Load())
	history, err := s.History(ctx, o.ID)
	require.NoError(t, err)
	require.Len(t, history, 2)
}

func TestStorageIsolationAndErrors(t *testing.T) {
	m := repository.NewMemory()
	ctx := context.Background()
	o := domain.Order{ID: "id", Items: []domain.Item{{Name: "original"}}, History: []domain.StatusChange{{Status: domain.StatusNew}}}
	require.NoError(t, m.Create(ctx, o))
	require.ErrorIs(t, m.Create(ctx, o), domain.ErrOrderExists)
	o.Items[0].Name = "mutated"
	got, err := m.Get(ctx, "id")
	require.NoError(t, err)
	require.Equal(t, "original", got.Items[0].Name)
	got.History[0].Status = domain.StatusCancelled
	list, err := m.List(ctx)
	require.NoError(t, err)
	list[0].Items[0].Name = "list mutation"
	_, err = m.Update(ctx, "id", func(o *domain.Order) error { o.Items[0].Name = "failed mutation"; return errors.New("fail") })
	require.Error(t, err)
	got, err = m.Get(ctx, "id")
	require.NoError(t, err)
	require.Equal(t, "original", got.Items[0].Name)
	require.Equal(t, domain.StatusNew, got.History[0].Status)
	_, err = m.Update(ctx, "missing", func(*domain.Order) error { return nil })
	require.ErrorIs(t, err, domain.ErrOrderNotFound)
	_, err = m.Get(ctx, "missing")
	require.ErrorIs(t, err, domain.ErrOrderNotFound)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	require.ErrorIs(t, m.Create(cancelled, o), context.Canceled)
	_, err = m.Get(cancelled, "id")
	require.ErrorIs(t, err, context.Canceled)
	_, err = m.List(cancelled)
	require.ErrorIs(t, err, context.Canceled)
	_, err = m.Update(cancelled, "id", func(*domain.Order) error { t.Fatal("must not execute"); return nil })
	require.ErrorIs(t, err, context.Canceled)
}

func TestListOrdering(t *testing.T) {
	m := repository.NewMemory()
	ctx := context.Background()
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	for _, order := range []domain.Order{
		{ID: "b", CreatedAt: now},
		{ID: "a", CreatedAt: now},
		{ID: "older", CreatedAt: now.Add(-time.Hour)},
	} {
		require.NoError(t, m.Create(ctx, order))
	}
	orders, err := m.List(ctx)
	require.NoError(t, err)
	require.Len(t, orders, 3)
	require.Equal(t, []string{"older", "a", "b"}, []string{orders[0].ID, orders[1].ID, orders[2].ID})
}

func TestUpdateCancelledBeforeCommit(t *testing.T) {
	m := repository.NewMemory()
	original := domain.Order{ID: "id", Status: domain.StatusNew}
	require.NoError(t, m.Create(context.Background(), original))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, err := m.Update(ctx, "id", func(order *domain.Order) error {
		order.Status = domain.StatusProcessing
		cancel()
		return nil
	})
	require.ErrorIs(t, err, context.Canceled)
	stored, err := m.Get(context.Background(), "id")
	require.NoError(t, err)
	require.Equal(t, original, stored)
}

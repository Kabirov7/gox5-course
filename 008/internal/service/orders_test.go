package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"lesson8/httpserver/internal/domain"
)

// A deliberately small fake replaces storage through the repository interface.
type fakeRepo struct {
	orders map[string]domain.Order
	err    error
}

func (f *fakeRepo) Create(_ context.Context, o domain.Order) error {
	if f.err != nil {
		return f.err
	}
	f.orders[o.ID] = o.Clone()
	return nil
}
func (f *fakeRepo) Get(_ context.Context, id string) (domain.Order, error) {
	if f.err != nil {
		return domain.Order{}, f.err
	}
	o, ok := f.orders[id]
	if !ok {
		return domain.Order{}, domain.ErrOrderNotFound
	}
	return o.Clone(), nil
}
func (f *fakeRepo) List(_ context.Context) ([]domain.Order, error) {
	if f.err != nil {
		return nil, f.err
	}
	out := []domain.Order{}
	for _, o := range f.orders {
		out = append(out, o.Clone())
	}
	return out, nil
}
func (f *fakeRepo) Update(ctx context.Context, id string, update func(*domain.Order) error) (domain.Order, error) {
	o, err := f.Get(ctx, id)
	if err != nil {
		return domain.Order{}, err
	}
	if err := update(&o); err != nil {
		return domain.Order{}, err
	}
	f.orders[id] = o.Clone()
	return o, nil
}

func newTestService() (*Orders, *fakeRepo) {
	f := &fakeRepo{orders: make(map[string]domain.Order)}
	s := NewOrders(f)
	s.now = func() time.Time { return time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC) }
	return s, f
}

func TestCreateValidationAndTotal(t *testing.T) {
	cases := []struct {
		name    string
		items   []domain.Item
		total   int64
		invalid bool
	}{
		{"nil", nil, 0, true}, {"empty", []domain.Item{}, 0, true},
		{"empty name", []domain.Item{{Name: "", Quantity: 1, Price: 1}}, 0, true},
		{"blank name", []domain.Item{{Name: " \t ", Quantity: 1, Price: 1}}, 0, true},
		{"zero quantity", []domain.Item{{Name: "a", Quantity: 0, Price: 1}}, 0, true},
		{"negative quantity", []domain.Item{{Name: "a", Quantity: -1, Price: 1}}, 0, true},
		{"zero price", []domain.Item{{Name: "a", Quantity: 1, Price: 0}}, 0, true},
		{"negative price", []domain.Item{{Name: "a", Quantity: 1, Price: -1}}, 0, true},
		{"multiply overflow", []domain.Item{{Name: "a", Quantity: 2, Price: math.MaxInt64}}, 0, true},
		{"sum overflow", []domain.Item{{Name: "a", Quantity: 1, Price: math.MaxInt64}, {Name: "b", Quantity: 1, Price: 1}}, 0, true},
		{"maximum total", []domain.Item{{Name: "a", Quantity: 1, Price: math.MaxInt64}}, math.MaxInt64, false},
		{"multiple items", []domain.Item{{Name: " Keyboard ", Quantity: 1, Price: 500000}, {Name: "Mouse", Quantity: 2, Price: 150000}}, 800000, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, f := newTestService()
			o, err := s.Create(context.Background(), domain.CreateOrder{Items: tc.items})
			if tc.invalid {
				require.ErrorIs(t, err, domain.ErrInvalidInput)
				var validation *domain.ValidationError
				require.ErrorAs(t, err, &validation)
				require.NotEmpty(t, validation.Field)
				require.Empty(t, f.orders)
				return
			}
			require.NoError(t, err)
			require.NotEmpty(t, o.ID)
			require.Equal(t, tc.total, o.TotalPrice)
			require.Equal(t, domain.StatusNew, o.Status)
			require.Equal(t, s.now(), o.CreatedAt)
			require.Equal(t, []domain.StatusChange{{Status: domain.StatusNew, ChangedAt: o.CreatedAt}}, o.History)
			require.Equal(t, o, f.orders[o.ID])
		})
	}
}

func TestStatusTransitionMatrix(t *testing.T) {
	statuses := []domain.Status{domain.StatusNew, domain.StatusProcessing, domain.StatusCompleted, domain.StatusCancelled}
	allowed := map[string]bool{"new/processing": true, "new/cancelled": true, "processing/completed": true, "processing/cancelled": true}
	for _, from := range statuses {
		for _, to := range statuses {
			t.Run(fmt.Sprintf("%s/%s", from, to), func(t *testing.T) {
				s, f := newTestService()
				ctx := context.Background()
				before := domain.Order{ID: "id", Status: from, History: []domain.StatusChange{{Status: from, ChangedAt: s.now()}}}
				f.orders["id"] = before
				o, err := s.ChangeStatus(ctx, "id", to)
				if !allowed[string(from)+"/"+string(to)] {
					require.ErrorIs(t, err, domain.ErrInvalidStatusTransition)
					require.Equal(t, before, f.orders["id"])
					return
				}
				require.NoError(t, err)
				require.Equal(t, to, o.Status)
				require.Len(t, o.History, 2)
				require.Equal(t, to, o.History[1].Status)
				require.Equal(t, s.now(), o.History[1].ChangedAt)
			})
		}
	}
}

func TestReadListAndHistory(t *testing.T) {
	s, _ := newTestService()
	ctx := context.Background()
	list, err := s.List(ctx)
	require.NoError(t, err)
	require.Empty(t, list)
	first, err := s.Create(ctx, domain.CreateOrder{Items: []domain.Item{{Name: "a", Quantity: 2, Price: 3}}})
	require.NoError(t, err)
	second, err := s.Create(ctx, domain.CreateOrder{Items: []domain.Item{{Name: "b", Quantity: 1, Price: 1}}})
	require.NoError(t, err)
	require.NotEqual(t, first.ID, second.ID)
	got, err := s.Get(ctx, first.ID)
	require.NoError(t, err)
	require.Equal(t, first, got)
	list, err = s.List(ctx)
	require.NoError(t, err)
	require.Len(t, list, 2)
	// Move the clock backwards to exercise chronological history guarantees.
	s.now = func() time.Time { return first.CreatedAt.Add(-time.Hour) }
	_, err = s.ChangeStatus(ctx, first.ID, domain.StatusProcessing)
	require.NoError(t, err)
	s.now = func() time.Time { return first.CreatedAt.Add(time.Hour) }
	_, err = s.ChangeStatus(ctx, first.ID, domain.StatusCompleted)
	require.NoError(t, err)
	history, err := s.History(ctx, first.ID)
	require.NoError(t, err)
	require.Len(t, history, 3)
	for i := 1; i < len(history); i++ {
		require.False(t, history[i].ChangedAt.Before(history[i-1].ChangedAt))
	}
	history[0].Status = domain.StatusCancelled
	again, err := s.History(ctx, first.ID)
	require.NoError(t, err)
	require.Equal(t, domain.StatusNew, again[0].Status)
	for _, id := range []string{"missing", ""} {
		_, err = s.Get(ctx, id)
		require.ErrorIs(t, err, domain.ErrOrderNotFound)
		_, err = s.History(ctx, id)
		require.ErrorIs(t, err, domain.ErrOrderNotFound)
		_, err = s.ChangeStatus(ctx, id, domain.StatusProcessing)
		require.ErrorIs(t, err, domain.ErrOrderNotFound)
	}
	_, err = s.ChangeStatus(ctx, first.ID, "unknown")
	require.ErrorIs(t, err, domain.ErrInvalidInput)
}

func TestFailures(t *testing.T) {
	boom := errors.New("storage unavailable")
	for _, op := range []string{"create", "get", "list", "history", "status", "id", "cancelled"} {
		t.Run(op, func(t *testing.T) {
			s, f := newTestService()
			ctx := context.Background()
			f.err = boom
			var err error
			switch op {
			case "create":
				_, err = s.Create(ctx, domain.CreateOrder{Items: []domain.Item{{Name: "a", Quantity: 1, Price: 1}}})
			case "get":
				_, err = s.Get(ctx, "id")
			case "list":
				_, err = s.List(ctx)
			case "history":
				_, err = s.History(ctx, "id")
			case "status":
				_, err = s.ChangeStatus(ctx, "id", domain.StatusProcessing)
			case "id":
				s.newID = func() (string, error) { return "", boom }
				_, err = s.Create(ctx, domain.CreateOrder{Items: []domain.Item{{Name: "a", Quantity: 1, Price: 1}}})
			case "cancelled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
				_, err = s.Create(ctx, domain.CreateOrder{})
				require.ErrorIs(t, err, context.Canceled)
				_, err = s.ChangeStatus(ctx, "id", domain.StatusProcessing)
				require.ErrorIs(t, err, context.Canceled)
				return
			}
			require.ErrorIs(t, err, boom)
		})
	}
}

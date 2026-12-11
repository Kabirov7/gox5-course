package service

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"lesson8/httpserver/internal/domain"
	"lesson8/httpserver/internal/uuidv7"
)

// OrderRepository owns stored data and returns independent snapshots.
type OrderRepository interface {
	Create(context.Context, domain.Order) error
	Get(context.Context, string) (domain.Order, error)
	List(context.Context) ([]domain.Order, error)
	// Update calls the callback exactly once under an exclusive lock. An error
	// rolls back the update. The callback must not reenter the repository.
	Update(context.Context, string, func(*domain.Order) error) (domain.Order, error)
}

// Orders implements order business rules. Its dependencies are immutable after
// construction, allowing a service to be shared between HTTP requests.
type Orders struct {
	repo  OrderRepository
	now   func() time.Time
	newID func() (string, error)
}

func NewOrders(repo OrderRepository) *Orders {
	return &Orders{repo: repo, now: time.Now, newID: uuidv7.New}
}

func (s *Orders) Create(ctx context.Context, input domain.CreateOrder) (domain.Order, error) {
	if err := ctx.Err(); err != nil {
		return domain.Order{}, err
	}
	items, total, err := prepareItems(input.Items)
	if err != nil {
		return domain.Order{}, err
	}
	id, err := s.newID()
	if err != nil {
		return domain.Order{}, fmt.Errorf("generate order ID: %w", err)
	}
	now := s.now().UTC()
	order := domain.Order{
		ID:         id,
		Items:      items,
		TotalPrice: total,
		Status:     domain.StatusNew,
		CreatedAt:  now,
		History:    []domain.StatusChange{{Status: domain.StatusNew, ChangedAt: now}},
	}
	if err := s.repo.Create(ctx, order); err != nil {
		return domain.Order{}, fmt.Errorf("create order: %w", err)
	}
	return order, nil
}

func (s *Orders) Get(ctx context.Context, id string) (domain.Order, error) {
	order, err := s.repo.Get(ctx, id)
	if err != nil {
		return domain.Order{}, fmt.Errorf("get order: %w", err)
	}
	return order, nil
}

func (s *Orders) List(ctx context.Context) ([]domain.Order, error) {
	orders, err := s.repo.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list orders: %w", err)
	}
	return orders, nil
}

func (s *Orders) ChangeStatus(ctx context.Context, id string, status domain.Status) (domain.Order, error) {
	if err := ctx.Err(); err != nil {
		return domain.Order{}, err
	}
	switch status {
	case domain.StatusNew, domain.StatusProcessing, domain.StatusCompleted, domain.StatusCancelled:
	default:
		return domain.Order{}, &domain.ValidationError{Field: "status", Message: "unknown status"}
	}
	order, err := s.repo.Update(ctx, id, func(order *domain.Order) error {
		if !canTransition(order.Status, status) {
			return domain.ErrInvalidStatusTransition
		}
		now := s.now().UTC()
		// Keep history chronological even if the wall clock moves backwards.
		if n := len(order.History); n > 0 && now.Before(order.History[n-1].ChangedAt) {
			now = order.History[n-1].ChangedAt
		}
		order.Status = status
		order.History = append(order.History, domain.StatusChange{Status: status, ChangedAt: now})
		return nil
	})
	if err != nil {
		return domain.Order{}, fmt.Errorf("change order status: %w", err)
	}
	return order, nil
}

func (s *Orders) History(ctx context.Context, id string) ([]domain.StatusChange, error) {
	order, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("order history: %w", err)
	}
	return slices.Clone(order.History), nil
}

func prepareItems(input []domain.Item) ([]domain.Item, int64, error) {
	if len(input) == 0 {
		return nil, 0, &domain.ValidationError{Field: "items", Message: "must not be empty"}
	}
	items := slices.Clone(input)
	var total int64
	for i := range items {
		item := &items[i]
		item.Name = strings.TrimSpace(item.Name)
		field := fmt.Sprintf("items[%d]", i)
		switch {
		case item.Name == "":
			return nil, 0, &domain.ValidationError{Field: field + ".name", Message: "must not be blank"}
		case item.Quantity <= 0:
			return nil, 0, &domain.ValidationError{Field: field + ".quantity", Message: "must be positive"}
		case item.Price <= 0:
			return nil, 0, &domain.ValidationError{Field: field + ".price", Message: "must be positive"}
		}
		// Both operands are positive. Check before multiplying or accumulating.
		if item.Price > (math.MaxInt64-total)/item.Quantity {
			return nil, 0, &domain.ValidationError{Field: "total_price", Message: "exceeds int64"}
		}
		total += item.Price * item.Quantity
	}
	return items, total, nil
}

func canTransition(from, to domain.Status) bool {
	switch from {
	case domain.StatusNew:
		return to == domain.StatusProcessing || to == domain.StatusCancelled
	case domain.StatusProcessing:
		return to == domain.StatusCompleted || to == domain.StatusCancelled
	default:
		return false
	}
}

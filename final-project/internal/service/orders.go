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

// OrderRepository хранит заказы и возвращает их копии.
type OrderRepository interface {
	Create(context.Context, domain.Order) error
	Get(context.Context, string) (domain.Order, error)
	List(context.Context) ([]domain.Order, error)
	// Update вызывает переданную функцию один раз под эксклюзивной блокировкой.
	// Если функция вернёт ошибку, изменения откатываются. Функция может менять
	// статус и дополнять историю. Вызывать методы репозитория из неё нельзя.
	Update(context.Context, string, func(*domain.Order) error) (domain.Order, error)
}

// Orders реализует бизнес-правила заказов. Зависимости задаются при создании,
// поэтому один экземпляр сервиса можно использовать в параллельных HTTP-запросах.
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
	now := s.now().UTC().Truncate(time.Microsecond)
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
		now := s.now().UTC().Truncate(time.Microsecond)
		// Если системные часы перевели назад, сохраняем хронологический порядок истории.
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
		// Цена и количество положительны. Проверяем переполнение до умножения и сложения.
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

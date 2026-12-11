package repository

import (
	"context"
	"sort"
	"sync"

	"lesson8/httpserver/internal/domain"
)

// Memory stores independent order snapshots and is safe for concurrent use.
// Construct it with NewMemory. A Memory must not be copied after first use.
type Memory struct {
	mu     sync.RWMutex
	orders map[string]domain.Order
}

func NewMemory() *Memory {
	return &Memory{orders: make(map[string]domain.Order)}
}

func (m *Memory) Create(ctx context.Context, order domain.Order) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, ok := m.orders[order.ID]; ok {
		return domain.ErrOrderExists
	}
	m.orders[order.ID] = order.Clone()
	return nil
}

func (m *Memory) Get(ctx context.Context, id string) (domain.Order, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return domain.Order{}, err
	}
	order, ok := m.orders[id]
	if !ok {
		return domain.Order{}, domain.ErrOrderNotFound
	}
	return order.Clone(), nil
}

func (m *Memory) List(ctx context.Context) ([]domain.Order, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.RLock()
	orders := make([]domain.Order, 0, len(m.orders))
	for _, order := range m.orders {
		orders = append(orders, order.Clone())
	}
	m.mu.RUnlock()

	// Sorting a private snapshot must not block writers.
	sort.Slice(orders, func(i, j int) bool {
		if orders[i].CreatedAt.Equal(orders[j].CreatedAt) {
			return orders[i].ID < orders[j].ID
		}
		return orders[i].CreatedAt.Before(orders[j].CreatedAt)
	})
	return orders, nil
}

// Update executes a business operation under the write lock. Failed operations
// leave the stored order unchanged; the callback must not call the repository.
func (m *Memory) Update(ctx context.Context, id string, update func(*domain.Order) error) (domain.Order, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return domain.Order{}, err
	}
	stored, ok := m.orders[id]
	if !ok {
		return domain.Order{}, domain.ErrOrderNotFound
	}
	order := stored.Clone()
	if err := update(&order); err != nil {
		return domain.Order{}, err
	}
	if err := ctx.Err(); err != nil {
		return domain.Order{}, err
	}
	m.orders[id] = order.Clone()
	return order.Clone(), nil
}

package domain

import (
	"errors"
	"slices"
	"time"
)

var (
	ErrOrderNotFound           = errors.New("order not found")
	ErrInvalidInput            = errors.New("invalid order data")
	ErrInvalidStatusTransition = errors.New("status transition is not allowed")
	ErrOrderExists             = errors.New("order already exists")
)

type Status string

const (
	StatusNew        Status = "new"
	StatusProcessing Status = "processing"
	StatusCompleted  Status = "completed"
	StatusCancelled  Status = "cancelled"
)

type Item struct {
	Name     string `json:"name"`
	Quantity int64  `json:"quantity"`
	Price    int64  `json:"price"`
}

type StatusChange struct {
	Status    Status    `json:"status"`
	ChangedAt time.Time `json:"changed_at"`
}

type Order struct {
	ID         string         `json:"id"`
	Items      []Item         `json:"items"`
	TotalPrice int64          `json:"total_price"`
	Status     Status         `json:"status"`
	CreatedAt  time.Time      `json:"created_at"`
	History    []StatusChange `json:"history"`
}

type CreateOrder struct {
	Items []Item `json:"items"`
}

// ValidationError describes a client-correctable field error. Field and Message
// are safe to expose over HTTP; wrapping errors may contain internal details.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string {
	return e.Field + ": " + e.Message
}

func (e *ValidationError) Unwrap() error {
	return ErrInvalidInput
}

// Clone prevents callers from modifying slices owned by the storage.
func (o Order) Clone() Order {
	o.Items = slices.Clone(o.Items)
	o.History = slices.Clone(o.History)
	return o
}

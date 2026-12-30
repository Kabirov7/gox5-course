package postgres

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"lesson8/httpserver/internal/domain"
)

type Orders struct {
	pool *pgxpool.Pool
}

func NewOrders(pool *pgxpool.Pool) *Orders {
	return &Orders{pool: pool}
}

func (p *Orders) Create(ctx context.Context, order domain.Order) error {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer rollback(tx)

	_, err = tx.Exec(ctx, `
		INSERT INTO orders (id, items, total_price, status, created_at)
		VALUES ($1, $2, $3, $4, $5)
	`, order.ID, order.Items, order.TotalPrice, order.Status, order.CreatedAt)
	var dbErr *pgconn.PgError
	if errors.As(err, &dbErr) && dbErr.Code == "23505" {
		return domain.ErrOrderExists
	}
	if err != nil {
		return err
	}
	if err := insertHistory(ctx, tx, order.ID, 0, order.History); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

const selectOrders = `
	SELECT o.id, o.items, o.total_price, o.status, o.created_at,
	       COALESCE((
	           SELECT json_agg(json_build_object('status', h.status, 'changed_at', h.changed_at)
	                           ORDER BY h.position)
	           FROM order_status_history h WHERE h.order_id = o.id
	       ), '[]'::json)
	FROM orders o
`

type orderReader interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func readOrder(ctx context.Context, db orderReader, id string) (domain.Order, error) {
	order, err := scanOrder(db.QueryRow(ctx, selectOrders+" WHERE o.id = $1", id))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Order{}, domain.ErrOrderNotFound
	}
	return order, err
}

func scanOrder(row pgx.Row) (domain.Order, error) {
	var order domain.Order
	if err := row.Scan(&order.ID, &order.Items, &order.TotalPrice, &order.Status, &order.CreatedAt, &order.History); err != nil {
		return domain.Order{}, err
	}
	order.CreatedAt = order.CreatedAt.UTC()
	for i := range order.History {
		order.History[i].ChangedAt = order.History[i].ChangedAt.UTC()
	}
	return order, nil
}

func (p *Orders) Get(ctx context.Context, id string) (domain.Order, error) {
	if !validTextID(id) {
		return domain.Order{}, domain.ErrOrderNotFound
	}
	return readOrder(ctx, p.pool, id)
}

func (p *Orders) List(ctx context.Context) ([]domain.Order, error) {
	rows, err := p.pool.Query(ctx, selectOrders+" ORDER BY o.created_at, o.id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	orders := make([]domain.Order, 0)
	for rows.Next() {
		order, err := scanOrder(rows)
		if err != nil {
			return nil, err
		}
		orders = append(orders, order)
	}
	return orders, rows.Err()
}

func (p *Orders) Update(ctx context.Context, id string, update func(*domain.Order) error) (domain.Order, error) {
	if !validTextID(id) {
		return domain.Order{}, domain.ErrOrderNotFound
	}
	tx, err := p.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return domain.Order{}, err
	}
	defer rollback(tx)

	var lockedID string
	err = tx.QueryRow(ctx, "SELECT id FROM orders WHERE id = $1 FOR UPDATE", id).Scan(&lockedID)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Order{}, domain.ErrOrderNotFound
	}
	if err != nil {
		return domain.Order{}, err
	}
	// Читаем историю отдельным SQL-запросом после получения блокировки.
	// Так видны переходы, зафиксированные во время ожидания блокировки.
	order, err := readOrder(ctx, tx, lockedID)
	if err != nil {
		return domain.Order{}, err
	}
	historyLength := len(order.History)
	if err := update(&order); err != nil {
		return domain.Order{}, err
	}
	if _, err := tx.Exec(ctx, "UPDATE orders SET status = $2 WHERE id = $1", id, order.Status); err != nil {
		return domain.Order{}, err
	}
	if err := insertHistory(ctx, tx, id, historyLength, order.History[historyLength:]); err != nil {
		return domain.Order{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Order{}, err
	}
	return order, nil
}

func insertHistory(ctx context.Context, tx pgx.Tx, id string, offset int, history []domain.StatusChange) error {
	for i, change := range history {
		_, err := tx.Exec(ctx, `
			INSERT INTO order_status_history (order_id, position, status, changed_at)
			VALUES ($1, $2, $3, $4)
		`, id, offset+i+1, change.Status, change.ChangedAt)
		if err != nil {
			return err
		}
	}
	return nil
}

func validTextID(id string) bool {
	return utf8.ValidString(id) && !strings.ContainsRune(id, 0)
}

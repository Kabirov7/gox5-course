package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"lesson8/httpserver/internal/domain"
)

type Users struct {
	pool *pgxpool.Pool
}

func NewUsers(pool *pgxpool.Pool) *Users {
	return &Users{pool: pool}
}

func (p *Users) List(ctx context.Context) ([]domain.User, error) {
	rows, err := p.pool.Query(ctx, "SELECT id, name, age FROM users ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	users := make([]domain.User, 0)
	for rows.Next() {
		user, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		users = append(users, user)
	}
	return users, rows.Err()
}

func (p *Users) Get(ctx context.Context, id string) (domain.User, error) {
	if !validTextID(id) {
		return domain.User{}, domain.ErrNotFound
	}
	user, err := scanUser(p.pool.QueryRow(ctx, "SELECT id, name, age FROM users WHERE id = $1", id))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.User{}, domain.ErrNotFound
	}
	return user, err
}

func scanUser(row pgx.Row) (domain.User, error) {
	var user domain.User
	var name []byte
	err := row.Scan(&user.ID, &name, &user.Age)
	user.Name = string(name)
	return user, err
}

func (p *Users) Create(ctx context.Context, user domain.User) error {
	// Храним имя в UTF-8-байтах, чтобы поддержать символ \u0000 из JSON.
	_, err := p.pool.Exec(ctx, "INSERT INTO users (id, name, age) VALUES ($1, $2, $3)", user.ID, []byte(user.Name), user.Age)
	return err
}

func (p *Users) Update(ctx context.Context, user domain.User) error {
	if !validTextID(user.ID) {
		return domain.ErrNotFound
	}
	result, err := p.pool.Exec(ctx, "UPDATE users SET name = $2, age = $3 WHERE id = $1", user.ID, []byte(user.Name), user.Age)
	if err == nil && result.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return err
}

func (p *Users) Delete(ctx context.Context, id string) error {
	if !validTextID(id) {
		return domain.ErrNotFound
	}
	result, err := p.pool.Exec(ctx, "DELETE FROM users WHERE id = $1", id)
	if err == nil && result.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return err
}

package service

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"lesson8/httpserver/internal/domain"
)

type userRepoStub struct {
	ctx     context.Context
	id      string
	user    domain.User
	created domain.User
	updated domain.User
	users   []domain.User
	err     error
}

func (r *userRepoStub) Create(ctx context.Context, user domain.User) error {
	r.ctx, r.created = ctx, user
	return r.err
}

func (r *userRepoStub) Get(ctx context.Context, id string) (domain.User, error) {
	r.ctx, r.id = ctx, id
	return r.user, r.err
}

func (r *userRepoStub) List(ctx context.Context) ([]domain.User, error) {
	r.ctx = ctx
	return r.users, r.err
}

func (r *userRepoStub) Update(ctx context.Context, user domain.User) error {
	r.ctx, r.updated = ctx, user
	return r.err
}

func (r *userRepoStub) Delete(ctx context.Context, id string) error {
	r.ctx, r.id = ctx, id
	return r.err
}

func TestUsersCreateAndUpdate(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	repo := &userRepoStub{}
	users := NewUsers(repo)
	name, age := " \tАлиса \n", 0

	created, err := users.Create(ctx, domain.UserInput{Name: &name, Age: &age})
	require.NoError(t, err)
	require.Regexp(t, `^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`, created.ID)
	require.Equal(t, domain.User{ID: created.ID, Name: "Алиса", Age: 0}, created)
	require.Equal(t, created, repo.created)
	require.Same(t, ctx, repo.ctx)

	newName, newAge := "  Алиса Иванова ", 31
	repo.ctx = nil
	updated, err := users.Update(ctx, created.ID, domain.UserInput{Name: &newName, Age: &newAge})
	require.NoError(t, err)
	require.Equal(t, domain.User{ID: created.ID, Name: "Алиса Иванова", Age: 31}, updated)
	require.Equal(t, updated, repo.updated)
	require.Same(t, ctx, repo.ctx)
}

func TestUsersValidationDoesNotCallRepository(t *testing.T) {
	name, blank, age, negative := "Алиса", " \t\n", 30, -1
	tests := []struct {
		name  string
		input domain.UserInput
		want  string
	}{
		{"missing_name", domain.UserInput{Age: &age}, "name is required and must not be blank"},
		{"blank_name", domain.UserInput{Name: &blank, Age: &age}, "name is required and must not be blank"},
		{"missing_age", domain.UserInput{Name: &name}, "age is required"},
		{"negative_age", domain.UserInput{Name: &name, Age: &negative}, "age must be non-negative"},
	}
	ctx := context.Background()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &userRepoStub{}
			users := NewUsers(repo)

			_, err := users.Create(ctx, tt.input)
			require.ErrorIs(t, err, domain.ErrInvalidInput)
			require.EqualError(t, err, tt.want)
			require.Nil(t, repo.ctx)

			_, err = users.Update(ctx, "user-id", tt.input)
			require.ErrorIs(t, err, domain.ErrInvalidInput)
			require.EqualError(t, err, tt.want)
			require.Nil(t, repo.ctx)
		})
	}
}

func TestUsersGetListAndDelete(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	user := domain.User{ID: "user-id", Name: "Алиса", Age: 30}
	repo := &userRepoStub{user: user, users: []domain.User{user}}
	users := NewUsers(repo)

	got, err := users.Get(ctx, user.ID)
	require.NoError(t, err)
	require.Equal(t, user, got)
	require.Equal(t, user.ID, repo.id)
	require.Same(t, ctx, repo.ctx)

	repo.ctx = nil
	list, err := users.List(ctx)
	require.NoError(t, err)
	require.Equal(t, []domain.User{user}, list)
	require.Same(t, ctx, repo.ctx)

	repo.ctx, repo.id = nil, ""
	require.NoError(t, users.Delete(ctx, user.ID))
	require.Equal(t, user.ID, repo.id)
	require.Same(t, ctx, repo.ctx)
}

func TestUsersRepositoryErrors(t *testing.T) {
	ctx := context.Background()
	name, age := "Алиса", 30
	input := domain.UserInput{Name: &name, Age: &age}
	const id = "user-id"
	unavailable := errors.New("repository unavailable")
	tests := []struct {
		name string
		want error
		call func(*Users) error
	}{
		{"create", unavailable, func(s *Users) error { _, err := s.Create(ctx, input); return err }},
		{"get", domain.ErrNotFound, func(s *Users) error { _, err := s.Get(ctx, id); return err }},
		{"list", unavailable, func(s *Users) error { _, err := s.List(ctx); return err }},
		{"update", domain.ErrNotFound, func(s *Users) error { _, err := s.Update(ctx, id, input); return err }},
		{"delete", domain.ErrNotFound, func(s *Users) error { return s.Delete(ctx, id) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			users := NewUsers(&userRepoStub{err: tt.want})
			require.ErrorIs(t, tt.call(users), tt.want)
		})
	}
}

package service

import (
	"context"
	"fmt"
	"strings"

	"lesson8/httpserver/internal/domain"
	"lesson8/httpserver/internal/uuidv7"
)

type UserRepository interface {
	Create(context.Context, domain.User) error
	Get(context.Context, string) (domain.User, error)
	List(context.Context) ([]domain.User, error)
	Update(context.Context, domain.User) error
	Delete(context.Context, string) error
}

type Users struct {
	repo UserRepository
}

func NewUsers(repo UserRepository) *Users {
	return &Users{repo: repo}
}

func (s *Users) Create(ctx context.Context, input domain.UserInput) (domain.User, error) {
	user, err := prepareUser(input)
	if err != nil {
		return domain.User{}, err
	}
	user.ID, err = uuidv7.New()
	if err != nil {
		return domain.User{}, fmt.Errorf("generate user ID: %w", err)
	}
	if err := s.repo.Create(ctx, user); err != nil {
		return domain.User{}, fmt.Errorf("create user: %w", err)
	}
	return user, nil
}

func (s *Users) Get(ctx context.Context, id string) (domain.User, error) {
	user, err := s.repo.Get(ctx, id)
	if err != nil {
		return domain.User{}, fmt.Errorf("get user: %w", err)
	}
	return user, nil
}

func (s *Users) List(ctx context.Context) ([]domain.User, error) {
	users, err := s.repo.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	return users, nil
}

func (s *Users) Update(ctx context.Context, id string, input domain.UserInput) (domain.User, error) {
	user, err := prepareUser(input)
	if err != nil {
		return domain.User{}, err
	}
	user.ID = id
	if err := s.repo.Update(ctx, user); err != nil {
		return domain.User{}, fmt.Errorf("update user: %w", err)
	}
	return user, nil
}

func (s *Users) Delete(ctx context.Context, id string) error {
	if err := s.repo.Delete(ctx, id); err != nil {
		return fmt.Errorf("delete user: %w", err)
	}
	return nil
}

func prepareUser(input domain.UserInput) (domain.User, error) {
	var name string
	if input.Name != nil {
		name = strings.TrimSpace(*input.Name)
	}
	switch {
	case name == "":
		return domain.User{}, &domain.ValidationError{Message: "name is required and must not be blank"}
	case input.Age == nil:
		return domain.User{}, &domain.ValidationError{Message: "age is required"}
	case *input.Age < 0:
		return domain.User{}, &domain.ValidationError{Message: "age must be non-negative"}
	}
	return domain.User{Name: name, Age: *input.Age}, nil
}

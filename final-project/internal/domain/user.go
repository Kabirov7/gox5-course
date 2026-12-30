package domain

import "errors"

var ErrNotFound = errors.New("user not found")

type User struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Age  int    `json:"age"`
}

// UserInput отличает отсутствующие поля от пустого имени и нулевого возраста.
type UserInput struct {
	Name *string `json:"name"`
	Age  *int    `json:"age"`
}

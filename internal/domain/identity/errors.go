package identity

import (
	"errors"
)

var (
	ErrUnauthenticated = errors.New("unauthenticated")
	ErrDenied          = errors.New("access denied")
	ErrNotFound        = errors.New("resource not found")
	ErrInvalid         = errors.New("invalid input")
	ErrConflict        = errors.New("conflict")
)

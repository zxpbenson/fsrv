package service

import "errors"

// Sentinel errors for service layer error classification.
var (
	ErrNotFound    = errors.New("not found")
	ErrConflict    = errors.New("already exists")
	ErrInvalidPath = errors.New("invalid path")
)

// ServiceError wraps a user-facing message with a classifiable sentinel.
type ServiceError struct {
	Msg      string
	Sentinel error
}

func (e *ServiceError) Error() string { return e.Msg }
func (e *ServiceError) Unwrap() error { return e.Sentinel }

package core

import (
	"errors"
	"fmt"
)

var (
	ErrNotFound          = errors.New("resource not found")
	ErrAlreadyExists     = errors.New("resource already exists")
	ErrValidation        = errors.New("validation error")
	ErrInvalidTransition = errors.New("invalid state transition")
	ErrConflict          = errors.New("conflict")
	// ErrNginxSiteConflict means the hostname is already served by a Nginx site
	// not managed by Orbix. It wraps ErrConflict, so errors.Is(err, ErrConflict)
	// still holds (HTTP 409).
	ErrNginxSiteConflict = fmt.Errorf("%w: hostname already served by an existing nginx site", ErrConflict)
)

// ValidationIssue describes a single field validation error without stopping at the first error.
type ValidationIssue struct {
	Field   string
	Message string
}

// ValidationError wraps ErrValidation with a specific field and reason.
type ValidationError struct {
	Field   string
	Message string
}

func (e ValidationError) Error() string {
	if e.Field == "" {
		return fmt.Sprintf("validation error: %s", e.Message)
	}
	return fmt.Sprintf("validation error on %q: %s", e.Field, e.Message)
}

func (e ValidationError) Unwrap() error {
	return ErrValidation
}

func NewValidationError(field, message string) error {
	return ValidationError{Field: field, Message: message}
}

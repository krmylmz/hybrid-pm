// Package apperr defines the error kinds that domain code returns and the
// HTTP layer maps to status codes. Messages are safe to show to API clients.
package apperr

import (
	"errors"
	"fmt"
)

// Kind classifies an error for the HTTP layer.
type Kind int

const (
	KindValidation Kind = iota + 1 // 422
	KindNotFound                   // 404
	KindConflict                   // 409
	KindForbidden                  // 403
)

// Error is a client-facing error. Field is set for validation errors.
type Error struct {
	Kind  Kind
	Code  string
	Field string
	Msg   string
}

func (e *Error) Error() string {
	if e.Field != "" {
		return e.Field + ": " + e.Msg
	}
	return e.Msg
}

// Invalid reports a bad input field.
func Invalid(field, format string, args ...any) error {
	return &Error{Kind: KindValidation, Code: "invalid", Field: field, Msg: fmt.Sprintf(format, args...)}
}

// NotFound reports a missing (or invisible to this tenant) resource.
func NotFound(what string) error {
	return &Error{Kind: KindNotFound, Code: "not_found", Msg: what + " not found"}
}

// Conflict reports a state or uniqueness conflict.
func Conflict(code, msg string) error {
	return &Error{Kind: KindConflict, Code: code, Msg: msg}
}

// Forbidden reports a permission problem.
func Forbidden(msg string) error {
	return &Error{Kind: KindForbidden, Code: "forbidden", Msg: msg}
}

// As returns the *Error in err's chain, if any.
func As(err error) (*Error, bool) {
	var e *Error
	ok := errors.As(err, &e)
	return e, ok
}

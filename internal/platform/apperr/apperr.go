// Package apperr is the one business-error type the domains return. A Kind says what went wrong in
// transport-neutral terms; the HTTP layer (httpx.Fail) maps it to a status, so a new error needs no
// edit in any handler and the domains stay free of net/http.
package apperr

import "errors"

// Kind is the category of a business error.
type Kind uint8

const (
	Invalid   Kind = iota + 1 // the request is wrong (422)
	NotFound                  // the subject does not exist (404)
	Forbidden                 // the actor may not do this (403)
	Conflict                  // the subject's state forbids it (409)
	Busy                      // the database gave up waiting; nothing was written, retry (503)
)

// CodeBusy is the code of every Busy error.
const CodeBusy = "SERVICE_BUSY"

// Error is a business error with a stable, client-visible Code.
type Error struct {
	Kind    Kind
	Code    string
	Message string
	cause   error
}

// New builds an *Error.
func New(kind Kind, code, message string) *Error {
	return &Error{Kind: kind, Code: code, Message: message}
}

// Validation is the common 422 input error.
func Validation(message string) *Error { return New(Invalid, "VALIDATION_ERROR", message) }

// NewBusy is the retryable error for a database that gave up (timeout, deadlock, serialization
// failure); cause stays reachable through errors.Is/As.
func NewBusy(cause error) *Error {
	return &Error{Kind: Busy, Code: CodeBusy, Message: "The ledger is busy; retry the request", cause: cause}
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

func (e *Error) Unwrap() error { return e.cause }

// As returns the *Error in err's chain.
func As(err error) (*Error, bool) {
	var e *Error
	ok := errors.As(err, &e)
	return e, ok
}

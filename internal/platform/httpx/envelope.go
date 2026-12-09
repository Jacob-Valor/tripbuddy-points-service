// Package httpx writes the tripbuddy-backend JSON envelope and carries the request id.
package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
)

// HeaderRequestID is read from the request and echoed on the response.
const HeaderRequestID = "X-Request-Id"

// maxRequestIDLen bounds a client-supplied id; longer ones are replaced.
const maxRequestIDLen = 128

// Error is an API error with a stable code; anything else is reported as 500.
type Error struct {
	Status  int
	Code    string
	Message string
	Fields  []FieldError
	Details any
}

type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

func NewError(status int, code, message string) *Error {
	return &Error{Status: status, Code: code, Message: message}
}

type requestIDKey struct{}

// RequestID returns the id set by WithRequestID, or "" outside a request.
func RequestID(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}

// WithRequestID uses the caller's X-Request-Id or generates a uuid, and echoes it on the response.
func WithRequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get(HeaderRequestID)
		if id == "" || len(id) > maxRequestIDLen || !printableASCII(id) {
			id = uuid.NewString()
		}
		w.Header().Set(HeaderRequestID, id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestIDKey{}, id)))
	})
}

func printableASCII(s string) bool {
	for i := range len(s) {
		if s[i] < 0x21 || s[i] > 0x7e {
			return false
		}
	}
	return true
}

func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// TimestampLayout is the envelope timestamp: RFC 3339, UTC, microseconds, Z.
const TimestampLayout = "2006-01-02T15:04:05.000000Z07:00"

type Success struct {
	Success   bool   `json:"success"`
	Data      any    `json:"data"`
	Message   string `json:"message"`
	Timestamp string `json:"timestamp"`
	RequestID string `json:"request_id"`
}

type Failure struct {
	Success bool        `json:"success"`
	Error   ErrorBody   `json:"error"`
	Meta    FailureMeta `json:"meta"`
}

type ErrorBody struct {
	Code       string       `json:"code"`
	Message    string       `json:"message"`
	StatusCode int          `json:"status_code"`
	Fields     []FieldError `json:"fields"`
	Details    any          `json:"details"`
}

type FailureMeta struct {
	Timestamp string `json:"timestamp"`
	RequestID string `json:"request_id"`
	Path      string `json:"path"`
	Method    string `json:"method"`
}

// WriteSuccess writes the success envelope. The timestamp is UTC with its offset (Z), as the API
// contract requires of every datetime; it was Python's naive utcnow().isoformat() before.
func WriteSuccess(w http.ResponseWriter, r *http.Request, status int, data any, message string) {
	if message == "" {
		message = "Operation successful"
	}
	WriteJSON(w, status, Success{
		Success:   true,
		Data:      data,
		Message:   message,
		Timestamp: time.Now().UTC().Format(TimestampLayout),
		RequestID: RequestID(r.Context()),
	})
}

// WriteError writes the error envelope; a non-*Error becomes 500 INTERNAL_SERVER_ERROR without leaking its text.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	var e *Error
	if !errors.As(err, &e) {
		e = NewError(http.StatusInternalServerError, "INTERNAL_SERVER_ERROR", "An unexpected error occurred")
	}
	fields := e.Fields
	if fields == nil {
		fields = []FieldError{}
	}
	WriteJSON(w, e.Status, Failure{
		Error: ErrorBody{Code: e.Code, Message: e.Message, StatusCode: e.Status, Fields: fields, Details: e.Details},
		Meta: FailureMeta{
			Timestamp: time.Now().UTC().Format(TimestampLayout),
			RequestID: RequestID(r.Context()),
			Path:      r.URL.Path,
			Method:    r.Method,
		},
	})
}

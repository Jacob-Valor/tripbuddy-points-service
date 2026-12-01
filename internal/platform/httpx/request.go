package httpx

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// FieldErr is a 422 that names the input field it is about. An error with no field is
// apperr.Validation, answered by Fail like every domain error.
func FieldErr(field, msg string) *Error {
	e := NewError(http.StatusUnprocessableEntity, "VALIDATION_ERROR", msg)
	e.Fields = []FieldError{{Field: field, Message: msg}}
	return e
}

// QueryInt reads an optional whole-number query parameter; absent is 0.
func QueryInt(r *http.Request, name string, bits int) (int64, error) {
	v := r.URL.Query().Get(name)
	if v == "" {
		return 0, nil
	}
	return strconv.ParseInt(v, 10, bits)
}

// MaxJSONBody caps staff request bodies; every body there is a few fields.
const MaxJSONBody = 16 << 10

// ErrBadBody answers a body that DecodeJSON refused.
var ErrBadBody = apperr.Validation("Body is not valid JSON for this request")

// DecodeJSON reads a small JSON body strictly: unknown fields (an actor id, say) are refused.
func DecodeJSON(w http.ResponseWriter, r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, MaxJSONBody))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

// Decode is DecodeJSON that answers a bad body itself; an empty body is a bad body.
func Decode(w http.ResponseWriter, r *http.Request, log *slog.Logger, v any) bool {
	if err := DecodeJSON(w, r, v); err != nil {
		Fail(w, r, log, ErrBadBody)
		return false
	}
	return true
}

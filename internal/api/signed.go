package api

import (
	"errors"
	"io"
	"net/http"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/authn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
)

// Signed internal calls (events, feed, kill switches) carry these headers; the signature covers
// "<timestamp>.<body>" with the route's secret (EVENTS_SECRET or ADMIN_SECRET).
const (
	HeaderEventID   = "X-Event-Id"
	HeaderSignature = "X-Signature"
	HeaderTimestamp = "X-Timestamp"
)

// MaxEventBody caps signed internal request bodies (events and admin calls).
const MaxEventBody = 64 << 10

var (
	errInvalidSignature = httpx.NewError(http.StatusUnauthorized, "INVALID_SIGNATURE", "Request signature is missing or invalid")
	errStaleTimestamp   = httpx.NewError(http.StatusUnauthorized, "INVALID_SIGNATURE", "Request timestamp is missing or outside the allowed window")
	errBodyTooLarge     = httpx.NewError(http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "Request body is too large")
)

// readSigned reads the body (capped at MaxEventBody) and checks its X-Timestamp/X-Signature against
// secret; on failure it has written the error response and returns false.
func (s *server) readSigned(w http.ResponseWriter, r *http.Request, secret string) ([]byte, bool) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxEventBody))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			httpx.WriteError(w, r, errBodyTooLarge)
			return nil, false
		}
		httpx.Fail(w, r, s.Log, apperr.Validation("Could not read request body"))
		return nil, false
	}
	err = authn.VerifyRequest(secret, r.Header.Get(HeaderTimestamp), r.Header.Get(HeaderSignature), raw, s.Now())
	switch {
	case errors.Is(err, authn.ErrStaleTimestamp):
		httpx.WriteError(w, r, errStaleTimestamp)
		return nil, false
	case err != nil:
		httpx.WriteError(w, r, errInvalidSignature)
		return nil, false
	}
	return raw, true
}

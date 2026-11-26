package api

import (
	"context"
	"errors"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/authn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
)

// Signed internal calls (events, feed, kill switches) carry these headers; the signature covers
// method, request target, timestamp, nonce and body hash (authn) with the route's secret.
const (
	HeaderEventID   = "X-Event-Id"
	HeaderSignature = "X-Signature"
	HeaderTimestamp = "X-Timestamp"
	HeaderNonce     = "X-Nonce"
)

// Callers, one per secret; a nonce is single-use within its caller (request_nonces.caller).
const (
	callerEvents = "events" // EVENTS_SECRET: the Python relay and the backend feed reader
	callerAdmin  = "admin"  // ADMIN_SECRET: tripbuddy-backend admin calls
)

const MaxEventBody = 64 << 10

var (
	errInvalidSignature = httpx.NewError(http.StatusUnauthorized, "INVALID_SIGNATURE", "Request signature is missing or invalid")
	errStaleTimestamp   = httpx.NewError(http.StatusUnauthorized, "INVALID_SIGNATURE", "Request timestamp is missing or outside the allowed window")
	errReplayed         = httpx.NewError(http.StatusUnauthorized, "INVALID_SIGNATURE", "Request nonce was already used")
	errBodyTooLarge     = httpx.NewError(http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "Request body is too large")
)

type signedBodyKey struct{}

// requireSigned guards the /internal group. It reads the body (capped at MaxEventBody), verifies
// the call with the verifier of the matched route (verifiers, keyed "METHOD pattern"), records the
// nonce, and hands the verified bytes to the handler (signedBody). A route with no verifier is
// refused, so a route added to the group without a secret never runs unauthenticated.
func (s *server) requireSigned(verifiers map[string]*authn.Verifier) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rctx := chi.RouteContext(r.Context())
			v := verifiers[rctx.RouteMethod+" "+rctx.RoutePattern()]
			if v == nil {
				httpx.WriteError(w, r, errInvalidSignature)
				return
			}
			raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxEventBody))
			if err != nil {
				var tooLarge *http.MaxBytesError
				if errors.As(err, &tooLarge) {
					httpx.WriteError(w, r, errBodyTooLarge)
					return
				}
				httpx.Fail(w, r, s.Log, apperr.Validation("Could not read request body"))
				return
			}
			err = v.Verify(r.Context(), authn.Signed{
				Method: r.Method, Path: r.RequestURI, Timestamp: r.Header.Get(HeaderTimestamp),
				Nonce: r.Header.Get(HeaderNonce), Signature: r.Header.Get(HeaderSignature), Body: raw,
			})
			switch {
			case err == nil:
				next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), signedBodyKey{}, raw)))
			case errors.Is(err, authn.ErrStaleTimestamp):
				httpx.WriteError(w, r, errStaleTimestamp)
			case errors.Is(err, authn.ErrReplayed):
				httpx.WriteError(w, r, errReplayed)
			case errors.Is(err, authn.ErrBadSignature):
				httpx.WriteError(w, r, errInvalidSignature)
			default: // nonce store unavailable: 503 when retryable, else 500
				httpx.Fail(w, r, s.Log, err)
			}
		})
	}
}

// signedBody is the raw body requireSigned verified.
func signedBody(ctx context.Context) []byte {
	b, _ := ctx.Value(signedBodyKey{}).([]byte)
	return b
}

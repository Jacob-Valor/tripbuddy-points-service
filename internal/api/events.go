package api

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/authn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
)

// Signed internal call headers (events and admin calls).
const (
	HeaderEventID   = "X-Event-Id"
	HeaderSignature = "X-Signature"
	HeaderTimestamp = "X-Timestamp"
)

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
		httpx.WriteError(w, r, validation("", "Could not read request body"))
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

func (s *server) postEvent(w http.ResponseWriter, r *http.Request) {
	raw, ok := s.readSigned(w, r, s.EventsSecret)
	if !ok {
		return
	}

	var ev ledger.Event
	if err := json.Unmarshal(raw, &ev); err != nil {
		httpx.WriteError(w, r, validation("", "Body is not a valid event"))
		return
	}
	if ev.EventID == "" || r.Header.Get(HeaderEventID) != ev.EventID {
		httpx.WriteError(w, r, validation("event_id", "X-Event-Id must equal body event_id"))
		return
	}

	res, err := s.Ledger.HandleEvent(r.Context(), ev, raw)
	if err != nil && clientGone(r) {
		s.writeDomainError(w, r, err)
		return
	}
	if err != nil {
		s.Log.WarnContext(r.Context(), "event rejected",
			slog.String("request_id", httpx.RequestID(r.Context())),
			slog.String("event_id", ev.EventID), slog.String("type", ev.Type), slog.Any("error", err))
		s.writeDomainError(w, r, err)
		return
	}
	s.Log.InfoContext(r.Context(), "event",
		slog.String("request_id", httpx.RequestID(r.Context())),
		slog.String("event_id", res.EventID), slog.String("type", res.Type), slog.String("outcome", res.Outcome),
		slog.Int("amount", res.Amount), slog.Bool("duplicate", res.Duplicate))
	msg := "Event processed"
	if res.Duplicate {
		msg = "Event already processed"
	}
	httpx.WriteSuccess(w, r, http.StatusOK, res, msg)
}

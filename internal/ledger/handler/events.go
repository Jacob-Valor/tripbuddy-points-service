package handler

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/paperplanehq/tripbuddy-points-service/internal/auth"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
)

// HeaderEventID repeats the body's event_id outside the signed body.
const HeaderEventID = "X-Event-Id"

// PostEvent takes one event from the backend relay; it runs behind auth.RequireSigned (EVENTS_SECRET).
func (h Public) PostEvent(w http.ResponseWriter, r *http.Request) {
	raw := auth.SignedBody(r.Context())

	var ev ledger.Event
	if err := json.Unmarshal(raw, &ev); err != nil {
		httpx.Fail(w, r, h.Log, apperr.Validation("Body is not a valid event"))
		return
	}
	if ev.EventID == "" || r.Header.Get(HeaderEventID) != ev.EventID {
		httpx.WriteError(w, r, httpx.FieldErr("event_id", "X-Event-Id must equal body event_id"))
		return
	}

	res, err := h.Ledger.HandleEvent(r.Context(), ev, raw)
	if err != nil {
		h.Log.WarnContext(r.Context(), "event rejected",
			slog.String("request_id", httpx.RequestID(r.Context())),
			slog.String("event_id", ev.EventID), slog.String("type", ev.Type), slog.Any("error", err))
		httpx.Fail(w, r, h.Log, err)
		return
	}
	h.Log.InfoContext(r.Context(), "event",
		slog.String("request_id", httpx.RequestID(r.Context())),
		slog.String("event_id", res.EventID), slog.String("type", res.Type), slog.String("outcome", res.Outcome),
		slog.Int("amount", res.Amount), slog.Bool("duplicate", res.Duplicate))
	msg := "Event processed"
	if res.Duplicate {
		msg = "Event already processed"
	}
	httpx.WriteSuccess(w, r, http.StatusOK, res, msg)
}

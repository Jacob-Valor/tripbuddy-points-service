package api

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
)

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
	if err != nil {
		if r.Context().Err() == nil { // a client that went away is not a rejected event
			s.Log.WarnContext(r.Context(), "event rejected",
				slog.String("request_id", httpx.RequestID(r.Context())),
				slog.String("event_id", ev.EventID), slog.String("type", ev.Type), slog.Any("error", err))
		}
		httpx.Fail(w, r, s.Log, err)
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

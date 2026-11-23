package api

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/killswitch"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
)

// Admin calls come from tripbuddy-backend, which checks the admin role; they are signed like events
// but with ADMIN_SECRET (GET signs the empty body).

func (s *server) listKillSwitches(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.readSigned(w, r, s.AdminSecret); !ok {
		return
	}
	list, err := s.KillSwitches.List(r.Context())
	if err != nil {
		s.writeDomainError(w, r, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, list, "Kill switches retrieved successfully")
}

type setKillSwitchBody struct {
	Off     *bool  `json:"off"`
	Reason  string `json:"reason"`
	ActorID string `json:"actor_id"`
}

func (s *server) putKillSwitch(w http.ResponseWriter, r *http.Request) {
	raw, ok := s.readSigned(w, r, s.AdminSecret)
	if !ok {
		return
	}
	var body setKillSwitchBody
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		httpx.WriteError(w, r, validation("", "Body must be {off, reason, actor_id}"))
		return
	}
	if body.Off == nil {
		httpx.WriteError(w, r, validation("off", "off is required"))
		return
	}
	sw, err := s.KillSwitches.Set(r.Context(), killswitch.Change{
		Key: chi.URLParam(r, "key"), Off: *body.Off, Reason: body.Reason, ActorID: body.ActorID,
	})
	if err != nil {
		s.writeDomainError(w, r, err)
		return
	}
	s.Log.InfoContext(r.Context(), "kill switch changed",
		slog.String("request_id", httpx.RequestID(r.Context())),
		slog.String("key", sw.Key), slog.Bool("off", sw.Off),
		slog.String("actor_id", sw.ChangedBy), slog.String("reason", sw.Reason))
	httpx.WriteSuccess(w, r, http.StatusOK, sw, "Kill switch updated")
}

package handler

import (
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/auth"
	"github.com/paperplanehq/tripbuddy-points-service/internal/killswitch"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
)

// Staff serves the dashboard's kill-switch routes (cmd/admin, behind Guard).
type Staff struct {
	Switches Switches
	Guard    *auth.StaffGuard
	Log      *slog.Logger
}

func (h Staff) List(w http.ResponseWriter, r *http.Request) {
	list, err := h.Switches.List(r.Context())
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	if list == nil {
		list = []killswitch.Switch{}
	}
	httpx.WriteSuccess(w, r, http.StatusOK, list, "Kill switches retrieved successfully")
}

type switchBody struct {
	Off    *bool  `json:"off"`
	Reason string `json:"reason"`
}

// Put records the change in kill_switch_changes (the switch audit) with the token's subject.
// Turning a feature back on needs a fresh sign-in (step-up, ID13); stopping one never does, so an
// abuse wave can always be cut off.
func (h Staff) Put(w http.ResponseWriter, r *http.Request) {
	var b switchBody
	if !httpx.Decode(w, r, h.Log, &b) {
		return
	}
	if b.Off == nil {
		httpx.Fail(w, r, h.Log, apperr.Validation("off is required"))
		return
	}
	if !*b.Off {
		if err := h.Guard.FreshAuth(r); err != nil {
			httpx.Fail(w, r, h.Log, err)
			return
		}
	}
	sw, err := h.Switches.Set(r.Context(), killswitch.Change{Key: chi.URLParam(r, "key"), Off: *b.Off, Reason: b.Reason,
		ActorID: auth.Staff(r.Context()).Subject})
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, sw, "Kill switch updated")
}

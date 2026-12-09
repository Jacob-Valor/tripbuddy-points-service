package handler

import (
	"net/http"

	"github.com/paperplanehq/tripbuddy-points-service/internal/auth"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
)

// GetStreak answers the signed-in user's own daily streak (auth.RequireUser, intent 0051).
func (h Public) GetStreak(w http.ResponseWriter, r *http.Request) {
	v, err := h.Ledger.Streak(r.Context(), auth.UserID(r.Context()))
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, v, "Streak retrieved successfully")
}

// GetStreakReminders serves the backend's 8 PM streak push list, signed with EVENTS_SECRET (the
// feed reader's caller; the signature covers the query).
func (h Public) GetStreakReminders(w http.ResponseWriter, r *http.Request) {
	limit, err := httpx.QueryInt(r, "limit", 32)
	if err != nil {
		httpx.WriteError(w, r, httpx.FieldErr("limit", "limit must be a whole number"))
		return
	}
	page, err := h.Ledger.StreakReminders(r.Context(), r.URL.Query().Get("after"), int(limit))
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, page, "Streak reminders retrieved successfully")
}

package handler

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/adjust"
	"github.com/paperplanehq/tripbuddy-points-service/internal/auth"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
)

// Creator statement disputes (intent 0045): bp.adjust records and closes, bp.read sees.

type disputeBody struct {
	UserID      string `json:"user_id"`
	PeriodMonth string `json:"period_month"`
	Channel     string `json:"channel"`
	ReceivedAt  string `json:"received_at"`
	Summary     string `json:"summary"`
	ClaimedLAK  *int64 `json:"claimed_lak"`
}

// OpenDispute is POST /api/v1/admin/creator-disputes.
func (h Staff) OpenDispute(w http.ResponseWriter, r *http.Request) {
	var b disputeBody
	if !httpx.Decode(w, r, h.Log, &b) {
		return
	}
	d, err := h.Adjustments.OpenDispute(r.Context(), adjust.NewDispute{UserID: b.UserID, PeriodMonth: b.PeriodMonth, Channel: b.Channel,
		ReceivedAt: b.ReceivedAt, Summary: b.Summary, ClaimedLAK: b.ClaimedLAK, OpenedBy: auth.Staff(r.Context()).Subject})
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusCreated, d, "Dispute recorded")
}

// AnswerDispute is POST /api/v1/admin/creator-disputes/{id}/answered (no input).
func (h Staff) AnswerDispute(w http.ResponseWriter, r *http.Request) {
	if !emptyBody(w, r, h) {
		return
	}
	d, err := h.Adjustments.AnswerDispute(r.Context(), chi.URLParam(r, "id"), auth.Staff(r.Context()).Subject)
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, d, "Dispute answered")
}

// NoChange is POST /api/v1/admin/creator-disputes/{id}/no-change.
func (h Staff) NoChange(w http.ResponseWriter, r *http.Request) {
	var b reasonBody
	if !httpx.Decode(w, r, h.Log, &b) {
		return
	}
	d, err := h.Adjustments.NoChange(r.Context(), chi.URLParam(r, "id"), auth.Staff(r.Context()).Subject, b.Reason)
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, d, "Dispute closed with no change")
}

// Disputes is GET /api/v1/admin/creator-disputes.
func (h Staff) Disputes(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, ok := h.limit(w, r)
	if !ok {
		return
	}
	var overdue bool
	switch q.Get("overdue") {
	case "":
	case "true":
		overdue = true
	default:
		httpx.Fail(w, r, h.Log, apperr.Validation("overdue must be true"))
		return
	}
	list, err := h.Adjustments.Disputes(r.Context(), adjust.DisputeFilter{Status: q.Get("status"), PeriodMonth: q.Get("period_month"),
		UserID: q.Get("user_id"), Overdue: overdue, Limit: limit})
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, list, "Disputes retrieved successfully")
}

// Dispute is GET /api/v1/admin/creator-disputes/{id}.
func (h Staff) Dispute(w http.ResponseWriter, r *http.Request) {
	d, err := h.Adjustments.DisputeDetail(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, d, "Dispute retrieved successfully")
}

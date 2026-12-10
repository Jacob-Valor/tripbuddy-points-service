// Package handler is the staff adjustments' HTTP routes (cmd/admin, behind auth.StaffGuard); the
// actor of every action is the staff token's subject.
package handler

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/adjust"
	"github.com/paperplanehq/tripbuddy-points-service/internal/auth"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
)

// Adjustments is what the routes need from adjust.Service.
type Adjustments interface {
	Request(ctx context.Context, n adjust.NewRequest) (adjust.Request, error)
	Approve(ctx context.Context, id, approver, approverAppUser string) (adjust.Request, error)
	Reject(ctx context.Context, id, approver, reason string) (adjust.Request, error)
	Get(ctx context.Context, id string) (adjust.Request, error)
	List(ctx context.Context, f adjust.Filter) ([]adjust.Request, error)
	OpenDispute(ctx context.Context, n adjust.NewDispute) (adjust.Dispute, error)
	AnswerDispute(ctx context.Context, id, actor string) (adjust.Dispute, error)
	NoChange(ctx context.Context, id, actor, reason string) (adjust.Dispute, error)
	Disputes(ctx context.Context, f adjust.DisputeFilter) ([]adjust.Dispute, error)
	DisputeDetail(ctx context.Context, id string) (adjust.DisputeDetail, error)
}

type Staff struct {
	Adjustments Adjustments
	Log         *slog.Logger
}

func (h Staff) List(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, ok := h.limit(w, r)
	if !ok {
		return
	}
	list, err := h.Adjustments.List(r.Context(), adjust.Filter{Status: q.Get("status"), UserID: q.Get("user_id"), Target: q.Get("target"), Limit: limit})
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	if list == nil {
		list = []adjust.Request{}
	}
	httpx.WriteSuccess(w, r, http.StatusOK, list, "Adjustments retrieved successfully")
}

func (h Staff) Get(w http.ResponseWriter, r *http.Request) {
	a, err := h.Adjustments.Get(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, a, "Adjustment retrieved successfully")
}

type createBody struct {
	UserID          string `json:"user_id"`
	Amount          int    `json:"amount"`
	Reason          string `json:"reason"`
	Target          string `json:"target"`
	CreatorKind     string `json:"creator_kind"`
	DisputeID       string `json:"dispute_id"`
	HoldID          *int64 `json:"hold_id"`
	CorrectsEntryID *int64 `json:"corrects_entry_id"`
}

func (h Staff) Create(w http.ResponseWriter, r *http.Request) {
	var b createBody
	if !httpx.Decode(w, r, h.Log, &b) {
		return
	}
	staff := auth.Staff(r.Context())
	a, err := h.Adjustments.Request(r.Context(), adjust.NewRequest{UserID: b.UserID, Amount: b.Amount, Reason: b.Reason,
		RequestedBy: staff.Subject, RequesterAppUser: staff.AppUser, Target: b.Target, CreatorKind: b.CreatorKind, DisputeID: b.DisputeID, HoldID: b.HoldID,
		CorrectsEntryID: b.CorrectsEntryID})
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusCreated, a, "Adjustment recorded")
}

// Approve takes no input; an empty body and {} are the same, anything else is refused.
func (h Staff) Approve(w http.ResponseWriter, r *http.Request) {
	if !emptyBody(w, r, h) {
		return
	}
	staff := auth.Staff(r.Context())
	a, err := h.Adjustments.Approve(r.Context(), chi.URLParam(r, "id"), staff.Subject, staff.AppUser)
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, a, "Adjustment approved")
}

type reasonBody struct {
	Reason string `json:"reason"`
}

// Reject is also the requester's Withdraw (T23 option (a)): the service tells them apart by actor.
func (h Staff) Reject(w http.ResponseWriter, r *http.Request) {
	var b reasonBody
	if !httpx.Decode(w, r, h.Log, &b) {
		return
	}
	a, err := h.Adjustments.Reject(r.Context(), chi.URLParam(r, "id"), auth.Staff(r.Context()).Subject, b.Reason)
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	msg := "Adjustment rejected"
	if a.Status == adjust.StatusWithdrawn {
		msg = "Adjustment withdrawn"
	}
	httpx.WriteSuccess(w, r, http.StatusOK, a, msg)
}

// limit reads the optional ?limit= of a list route.
func (h Staff) limit(w http.ResponseWriter, r *http.Request) (int, bool) {
	v := r.URL.Query().Get("limit")
	if v == "" {
		return 0, true
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		httpx.Fail(w, r, h.Log, apperr.Validation("limit must be a whole number"))
		return 0, false
	}
	return n, true
}

// emptyBody accepts no body or {}; anything else is refused.
func emptyBody(w http.ResponseWriter, r *http.Request, h Staff) bool {
	var b struct{}
	if err := httpx.DecodeJSON(w, r, &b); err != nil && !errors.Is(err, io.EOF) {
		httpx.Fail(w, r, h.Log, httpx.ErrBadBody)
		return false
	}
	return true
}

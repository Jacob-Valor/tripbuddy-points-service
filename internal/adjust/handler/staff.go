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
}

type Staff struct {
	Adjustments Adjustments
	Log         *slog.Logger
}

func (h Staff) List(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var limit int
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			httpx.Fail(w, r, h.Log, apperr.Validation("limit must be a whole number"))
			return
		}
		limit = n
	}
	list, err := h.Adjustments.List(r.Context(), adjust.Filter{Status: q.Get("status"), UserID: q.Get("user_id"), Limit: limit})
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
	UserID string `json:"user_id"`
	Amount int    `json:"amount"`
	Reason string `json:"reason"`
}

func (h Staff) Create(w http.ResponseWriter, r *http.Request) {
	var b createBody
	if !httpx.Decode(w, r, h.Log, &b) {
		return
	}
	staff := auth.Staff(r.Context())
	a, err := h.Adjustments.Request(r.Context(), adjust.NewRequest{UserID: b.UserID, Amount: b.Amount, Reason: b.Reason,
		RequestedBy: staff.Subject, RequesterAppUser: staff.AppUser})
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusCreated, a, "Adjustment recorded")
}

// Approve takes no input; an empty body and {} are the same, anything else is refused.
func (h Staff) Approve(w http.ResponseWriter, r *http.Request) {
	var b struct{}
	if err := httpx.DecodeJSON(w, r, &b); err != nil && !errors.Is(err, io.EOF) {
		httpx.Fail(w, r, h.Log, httpx.ErrBadBody)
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

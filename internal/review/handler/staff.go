// Package handler is the staff review queue's HTTP routes (cmd/admin, behind auth.StaffGuard); the
// actor of every decision is the staff token's subject, with its app account (app_sub).
package handler

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/auth"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
	"github.com/paperplanehq/tripbuddy-points-service/internal/review"
)

// Reviews is what the routes need from review.Service.
type Reviews interface {
	List(ctx context.Context, f ledger.ReviewFilter) ([]ledger.Review, error)
	Get(ctx context.Context, id string) (ledger.Review, error)
	Approve(ctx context.Context, id string, by review.Actor, reason string) (ledger.ReviewDecided, error)
	Reject(ctx context.Context, id string, by review.Actor, reason string) (ledger.ReviewDecided, error)
}

type Staff struct {
	Reviews Reviews
	Log     *slog.Logger
}

// item is a review as staff see it: the row plus the queue it waits in ("" when none).
type item struct {
	ledger.Review
	ActionDay string `json:"action_day"`
	Queue     string `json:"queue,omitempty"`
}

func view(r ledger.Review) item {
	return item{Review: r, ActionDay: r.ActionDay.Format("2006-01-02"), Queue: r.Queue()}
}

// decision is a decided review and what it moved.
type decision struct {
	Review     item   `json:"review"`
	Outcome    string `json:"outcome,omitempty"`
	Amount     int    `json:"amount"`
	WrittenOff int    `json:"written_off,omitempty"`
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
	list, err := h.Reviews.List(r.Context(), ledger.ReviewFilter{Kind: q.Get("kind"), Limit: limit})
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	out := make([]item, len(list))
	for i, rv := range list {
		out[i] = view(rv)
	}
	httpx.WriteSuccess(w, r, http.StatusOK, out, "Review queue retrieved successfully")
}

func (h Staff) Get(w http.ResponseWriter, r *http.Request) {
	rv, err := h.Reviews.Get(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, view(rv), "Review retrieved successfully")
}

type reasonBody struct {
	Reason string `json:"reason"`
}

func (h Staff) Approve(w http.ResponseWriter, r *http.Request) {
	h.decide(w, r, h.Reviews.Approve, "Review approved")
}

func (h Staff) Reject(w http.ResponseWriter, r *http.Request) {
	h.decide(w, r, h.Reviews.Reject, "Review rejected")
}

func (h Staff) decide(w http.ResponseWriter, r *http.Request, fn func(context.Context, string, review.Actor, string) (ledger.ReviewDecided, error), msg string) {
	// An empty body is the same as {} (an approval needs no reason; a rejection then gets
	// REASON_REQUIRED).
	var b reasonBody
	if err := httpx.DecodeJSON(w, r, &b); err != nil && !errors.Is(err, io.EOF) {
		httpx.Fail(w, r, h.Log, httpx.ErrBadBody)
		return
	}
	staff := auth.Staff(r.Context())
	d, err := fn(r.Context(), chi.URLParam(r, "id"), review.Actor{Subject: staff.Subject, AppUser: staff.AppUser}, b.Reason)
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, decision{Review: view(d.After), Outcome: d.Outcome, Amount: d.Amount, WrittenOff: d.WrittenOff}, msg)
}

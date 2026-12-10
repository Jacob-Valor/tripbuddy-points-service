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

// Refusals is what the manual refusal refund routes need from adjust.Refusals (intent 0056).
type Refusals interface {
	Request(ctx context.Context, n adjust.NewRefusal) (adjust.Refusal, error)
	Approve(ctx context.Context, id, approver, approverAppUser string) (adjust.Refusal, error)
	Reject(ctx context.Context, id, actor, reason string) (adjust.Refusal, error)
	Get(ctx context.Context, id string) (adjust.Refusal, error)
	List(ctx context.Context, f adjust.RefusalFilter) ([]adjust.Refusal, error)
}

// RefusalRoutes serves /voucher-refunds; the actor of every action is the staff token's subject.
type RefusalRoutes struct {
	Refusals Refusals
	Log      *slog.Logger
}

func (h RefusalRoutes) List(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := adjust.RefusalFilter{Status: q.Get("status"), UserID: q.Get("user_id")}
	if v := q.Get("voucher_id"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 {
			httpx.Fail(w, r, h.Log, apperr.Validation("voucher_id must be a voucher id"))
			return
		}
		f.VoucherID = n
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			httpx.Fail(w, r, h.Log, apperr.Validation("limit must be a whole number"))
			return
		}
		f.Limit = n
	}
	list, err := h.Refusals.List(r.Context(), f)
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	if list == nil {
		list = []adjust.Refusal{}
	}
	httpx.WriteSuccess(w, r, http.StatusOK, list, "Refund requests retrieved successfully")
}

func (h RefusalRoutes) Get(w http.ResponseWriter, r *http.Request) {
	rq, err := h.Refusals.Get(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, rq, "Refund request retrieved successfully")
}

type refusalBody struct {
	VoucherID int64  `json:"voucher_id"`
	Reason    string `json:"reason"`
}

func (h RefusalRoutes) Create(w http.ResponseWriter, r *http.Request) {
	var b refusalBody
	if !httpx.Decode(w, r, h.Log, &b) {
		return
	}
	rq, err := h.Refusals.Request(r.Context(), adjust.NewRefusal{VoucherID: b.VoucherID, Reason: b.Reason,
		RequestedBy: auth.Staff(r.Context()).Subject})
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusCreated, rq, "Refund requested")
}

// Approve takes no input; an empty body and {} are the same, anything else is refused.
func (h RefusalRoutes) Approve(w http.ResponseWriter, r *http.Request) {
	var b struct{}
	if err := httpx.DecodeJSON(w, r, &b); err != nil && !errors.Is(err, io.EOF) {
		httpx.Fail(w, r, h.Log, httpx.ErrBadBody)
		return
	}
	staff := auth.Staff(r.Context())
	rq, err := h.Refusals.Approve(r.Context(), chi.URLParam(r, "id"), staff.Subject, staff.AppUser)
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, rq, "Refund approved")
}

// Reject is also the requester's withdrawal: the service tells them apart by actor.
func (h RefusalRoutes) Reject(w http.ResponseWriter, r *http.Request) {
	var b reasonBody
	if !httpx.Decode(w, r, h.Log, &b) {
		return
	}
	rq, err := h.Refusals.Reject(r.Context(), chi.URLParam(r, "id"), auth.Staff(r.Context()).Subject, b.Reason)
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	msg := "Refund rejected"
	if rq.Status == adjust.StatusWithdrawn {
		msg = "Refund withdrawn"
	}
	httpx.WriteSuccess(w, r, http.StatusOK, rq, msg)
}

// Package handler is the creator payout's staff routes (cmd/admin, behind auth.StaffGuard): the
// candidates of a batch, build, approve, reject or withdraw, the export file, the transfer records,
// the batch reads and the holds. The actor of every write is the staff token's subject.
package handler

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/auth"
	"github.com/paperplanehq/tripbuddy-points-service/internal/payout"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
)

// Payouts is what the routes need from payout.Service.
type Payouts interface {
	Candidates(ctx context.Context, kind, month string) (payout.Candidates, error)
	Build(ctx context.Context, kind, month, actor string) (payout.Batch, error)
	Approve(ctx context.Context, id, approver string, expectedTotal int64) (payout.Batch, error)
	Reject(ctx context.Context, id, actor, reason string) (payout.Batch, error)
	Get(ctx context.Context, id string) (payout.Batch, error)
	List(ctx context.Context, f payout.Filter) ([]payout.Batch, error)
	Export(ctx context.Context, id, actor string) (payout.File, error)
	RecordPaid(ctx context.Context, p payout.Paid) (payout.Line, error)
	RecordFailed(ctx context.Context, batchID, userID, reason, actor string) (payout.Line, error)
	Holds(ctx context.Context) (payout.HeldList, error)
	PlaceHold(ctx context.Context, userID, reason, actor string) (payout.Hold, error)
	ReleaseHold(ctx context.Context, r payout.Release) (payout.Hold, error)
}

type Staff struct {
	Payouts Payouts
	Guard   *auth.StaffGuard // the confirmed record's bp.approve and fresh sign-in
	Log     *slog.Logger
}

func (h Staff) Candidates(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	got, err := h.Payouts.Candidates(r.Context(), q.Get("kind"), q.Get("month"))
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, got, "Payout candidates retrieved successfully")
}

type buildBody struct {
	Month string `json:"month"`
	Kind  string `json:"kind"`
}

func (h Staff) Build(w http.ResponseWriter, r *http.Request) {
	var b buildBody
	if !httpx.Decode(w, r, h.Log, &b) {
		return
	}
	got, err := h.Payouts.Build(r.Context(), b.Kind, b.Month, auth.Staff(r.Context()).Subject)
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusCreated, got, "Payout batch built")
}

func (h Staff) List(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := payout.Filter{Status: q.Get("status"), Month: q.Get("month")}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			httpx.Fail(w, r, h.Log, apperr.Validation("limit must be a whole number"))
			return
		}
		f.Limit = n
	}
	list, err := h.Payouts.List(r.Context(), f)
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	if list == nil {
		list = []payout.Batch{}
	}
	httpx.WriteSuccess(w, r, http.StatusOK, list, "Payout batches retrieved successfully")
}

func (h Staff) Get(w http.ResponseWriter, r *http.Request) {
	got, err := h.Payouts.Get(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	if got.Lines == nil {
		got.Lines = []payout.Line{}
	}
	httpx.WriteSuccess(w, r, http.StatusOK, got, "Payout batch retrieved successfully")
}

type approveBody struct {
	ExpectedTotalLAK int64 `json:"expected_total_lak"`
}

// Approve stores the total the approver saw (expected_total_lak) as the approved total.
func (h Staff) Approve(w http.ResponseWriter, r *http.Request) {
	var b approveBody
	if !httpx.Decode(w, r, h.Log, &b) {
		return
	}
	got, err := h.Payouts.Approve(r.Context(), chi.URLParam(r, "id"), auth.Staff(r.Context()).Subject, b.ExpectedTotalLAK)
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, got, "Payout batch approved")
}

type reasonBody struct {
	Reason string `json:"reason"`
}

// Reject is also the requester's withdraw: the service tells them apart by actor.
func (h Staff) Reject(w http.ResponseWriter, r *http.Request) {
	var b reasonBody
	if !httpx.Decode(w, r, h.Log, &b) {
		return
	}
	got, err := h.Payouts.Reject(r.Context(), chi.URLParam(r, "id"), auth.Staff(r.Context()).Subject, b.Reason)
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	msg := "Payout batch rejected"
	if got.Status == payout.StatusWithdrawn {
		msg = "Payout batch withdrawn"
	}
	httpx.WriteSuccess(w, r, http.StatusOK, got, msg)
}

// Export sends the batch's CSV file; the file holds bank account numbers, so it is never cached.
func (h Staff) Export(w http.ResponseWriter, r *http.Request) {
	f, err := h.Payouts.Export(r.Context(), chi.URLParam(r, "id"), auth.Staff(r.Context()).Subject)
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	hd := w.Header()
	hd.Set("Content-Type", "text/csv; charset=utf-8")
	hd.Set("Content-Disposition", `attachment; filename="`+f.Name+`"`)
	hd.Set("Content-Length", strconv.Itoa(len(f.Body)))
	hd.Set("Cache-Control", "no-store")
	hd.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(f.Body) //nolint:gosec // G705: a text/csv attachment, nosniff; written by payout.writeCSV
}

type paidBody struct {
	BankReference string `json:"bank_reference"`
	ConfirmReason string `json:"confirm_reason"`
}

// Paid records a transfer. With confirm_reason it is the confirmed record of a transfer already
// made, which also needs bp.approve and a fresh sign-in.
func (h Staff) Paid(w http.ResponseWriter, r *http.Request) {
	var b paidBody
	if !httpx.Decode(w, r, h.Log, &b) {
		return
	}
	if b.ConfirmReason != "" {
		if !auth.Staff(r.Context()).Has(auth.PermApprove) {
			httpx.Fail(w, r, h.Log, apperr.New(apperr.Forbidden, "FORBIDDEN", "You do not have permission for this action"))
			return
		}
		if err := h.Guard.FreshAuth(r); err != nil {
			httpx.Fail(w, r, h.Log, err)
			return
		}
	}
	got, err := h.Payouts.RecordPaid(r.Context(), payout.Paid{BatchID: chi.URLParam(r, "id"), UserID: chi.URLParam(r, "user_id"),
		BankReference: b.BankReference, ConfirmReason: b.ConfirmReason, Actor: auth.Staff(r.Context()).Subject})
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, got, "Transfer recorded")
}

func (h Staff) Failed(w http.ResponseWriter, r *http.Request) {
	var b reasonBody
	if !httpx.Decode(w, r, h.Log, &b) {
		return
	}
	got, err := h.Payouts.RecordFailed(r.Context(), chi.URLParam(r, "id"), chi.URLParam(r, "user_id"), b.Reason, auth.Staff(r.Context()).Subject)
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, got, "Transfer recorded as failed")
}

// Holds is the held list: open holds and the creators waiting for the identity check.
func (h Staff) Holds(w http.ResponseWriter, r *http.Request) {
	got, err := h.Payouts.Holds(r.Context())
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, got, "Payout holds retrieved successfully")
}

type holdBody struct {
	UserID string `json:"user_id"`
	Reason string `json:"reason"`
}

// PlaceHold opens a fraud_review hold.
func (h Staff) PlaceHold(w http.ResponseWriter, r *http.Request) {
	var b holdBody
	if !httpx.Decode(w, r, h.Log, &b) {
		return
	}
	got, err := h.Payouts.PlaceHold(r.Context(), b.UserID, b.Reason, auth.Staff(r.Context()).Subject)
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusCreated, got, "Payout hold placed")
}

type releaseBody struct {
	Outcome   string `json:"outcome"`
	Reason    string `json:"reason"`
	RequestID string `json:"request_id"`
}

func (h Staff) ReleaseHold(w http.ResponseWriter, r *http.Request) {
	var b releaseBody
	if !httpx.Decode(w, r, h.Log, &b) {
		return
	}
	got, err := h.Payouts.ReleaseHold(r.Context(), payout.Release{HoldID: chi.URLParam(r, "id"), Outcome: b.Outcome, Reason: b.Reason,
		RequestID: b.RequestID, Actor: auth.Staff(r.Context()).Subject})
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, got, "Payout hold released")
}

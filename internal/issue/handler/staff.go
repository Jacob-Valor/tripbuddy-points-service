// Package handler is the issue log's HTTP routes (cmd/admin, behind auth.StaffGuard); the actor of
// every action is the staff token's subject.
package handler

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/auth"
	"github.com/paperplanehq/tripbuddy-points-service/internal/issue"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
)

// Issues is what the routes need from issue.Service.
type Issues interface {
	Request(ctx context.Context, n issue.NewRequest) (issue.Request, error)
	Approve(ctx context.Context, id, approver string) (issue.Request, error)
	Reject(ctx context.Context, id, actor, reason string) (issue.Request, error)
	Get(ctx context.Context, id string) (issue.Request, error)
	List(ctx context.Context, f issue.Filter) ([]issue.Request, error)
	Accounts(ctx context.Context) ([]issue.Account, error)
}

type Staff struct {
	Issues Issues
	Log    *slog.Logger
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
	status := q.Get("status")
	if status != "" && !slices.Contains(issue.Statuses, status) {
		httpx.Fail(w, r, h.Log, apperr.Validation("status must be one of "+strings.Join(issue.Statuses, ", ")))
		return
	}
	list, err := h.Issues.List(r.Context(), issue.Filter{Status: status, AccountID: q.Get("account_id"), Limit: limit})
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	if list == nil {
		list = []issue.Request{}
	}
	httpx.WriteSuccess(w, r, http.StatusOK, list, "Issue requests retrieved successfully")
}

func (h Staff) Get(w http.ResponseWriter, r *http.Request) {
	got, err := h.Issues.Get(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, got, "Issue request retrieved successfully")
}

type createBody struct {
	Kind        string `json:"kind"`
	AccountID   string `json:"account_id"`
	FromAccount string `json:"from_account"`
	Amount      int    `json:"amount"`
	Reason      string `json:"reason"`
}

func (h Staff) Create(w http.ResponseWriter, r *http.Request) {
	var b createBody
	if !httpx.Decode(w, r, h.Log, &b) {
		return
	}
	got, err := h.Issues.Request(r.Context(), issue.NewRequest{Kind: b.Kind, AccountID: b.AccountID, FromAccount: b.FromAccount,
		Amount: b.Amount, Reason: b.Reason, RequestedBy: auth.Staff(r.Context()).Subject})
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusCreated, got, "Issue request recorded")
}

// Approve takes no input; an empty body and {} are the same, anything else is refused.
func (h Staff) Approve(w http.ResponseWriter, r *http.Request) {
	var b struct{}
	if err := httpx.DecodeJSON(w, r, &b); err != nil && !errors.Is(err, io.EOF) {
		httpx.Fail(w, r, h.Log, httpx.ErrBadBody)
		return
	}
	got, err := h.Issues.Approve(r.Context(), chi.URLParam(r, "id"), auth.Staff(r.Context()).Subject)
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, got, "Issue request approved")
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
	got, err := h.Issues.Reject(r.Context(), chi.URLParam(r, "id"), auth.Staff(r.Context()).Subject, b.Reason)
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	msg := "Issue request rejected"
	if got.Status == issue.StatusWithdrawn {
		msg = "Issue request withdrawn"
	}
	httpx.WriteSuccess(w, r, http.StatusOK, got, msg)
}

func (h Staff) Accounts(w http.ResponseWriter, r *http.Request) {
	list, err := h.Issues.Accounts(r.Context())
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	if list == nil {
		list = []issue.Account{}
	}
	httpx.WriteSuccess(w, r, http.StatusOK, list, "Accounts retrieved successfully")
}

package handler

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/paperplanehq/tripbuddy-points-service/internal/auth"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
)

// TestGroups is what the staff test group routes need from ledger.TestGroups (intent 0054).
type TestGroups interface {
	State(ctx context.Context) (ledger.TestGroupView, error)
	Change(ctx context.Context, c ledger.TestGroupChange) (ledger.TestGroupRun, error)
}

// StaffTestGroup serves GET and PUT /api/v1/admin/test-group (cmd/admin, behind Guard).
type StaffTestGroup struct {
	TestGroups TestGroups
	Guard      *auth.StaffGuard
	Log        *slog.Logger
}

func (h StaffTestGroup) Get(w http.ResponseWriter, r *http.Request) {
	v, err := h.TestGroups.State(r.Context())
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, v, "Test group retrieved successfully")
}

type testGroupBody struct {
	Running *bool  `json:"running"`
	Split   string `json:"split"`
	Reason  string `json:"reason"`
}

// Put starts or ends the test. Starting withholds points from new users, so it needs a fresh
// sign-in (step-up, as turning a kill switch on); ending only gives points back and never does.
func (h StaffTestGroup) Put(w http.ResponseWriter, r *http.Request) {
	var b testGroupBody
	if !httpx.Decode(w, r, h.Log, &b) {
		return
	}
	if b.Running == nil {
		httpx.Fail(w, r, h.Log, apperr.Validation("running is required"))
		return
	}
	if *b.Running {
		if err := h.Guard.FreshAuth(r); err != nil {
			httpx.Fail(w, r, h.Log, err)
			return
		}
	}
	if _, err := h.TestGroups.Change(r.Context(), ledger.TestGroupChange{Running: *b.Running, Split: b.Split, Reason: b.Reason,
		ActorID: auth.Staff(r.Context()).Subject}); err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	v, err := h.TestGroups.State(r.Context())
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, v, "Test group updated")
}

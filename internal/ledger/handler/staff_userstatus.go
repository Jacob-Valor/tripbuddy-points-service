package handler

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
)

// UserStatuses is what the staff user status route needs from ledger.UserStatuses (intent 0046).
type UserStatuses interface {
	Status(ctx context.Context, userID string) (ledger.UserStatusView, error)
}

// StaffUserStatus serves GET /api/v1/admin/users/{userID}/status (cmd/admin, behind the guard):
// read only; bans are made in the backend admin and reach points as user.banned / user.unbanned.
type StaffUserStatus struct {
	Statuses UserStatuses
	Log      *slog.Logger
}

func (h StaffUserStatus) Get(w http.ResponseWriter, r *http.Request) {
	v, err := h.Statuses.Status(r.Context(), chi.URLParam(r, "userID"))
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, v, "User status retrieved successfully")
}

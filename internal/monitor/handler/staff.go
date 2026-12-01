// Package handler is the monitor's routes: the open alerts the dashboard shows (Staff, cmd/admin,
// behind auth.StaffGuard) and the signed route other services report alerts on (Internal, cmd/api).
package handler

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/monitor"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
)

type Alerts interface {
	ActiveAlerts(ctx context.Context) ([]monitor.Alert, error)
}

type Staff struct {
	Alerts Alerts
	Log    *slog.Logger
}

type alertView struct {
	ID       int64     `json:"id"`
	Rule     string    `json:"rule"`
	Severity string    `json:"severity"`
	Summary  string    `json:"summary"`
	OpenedAt time.Time `json:"opened_at"`
	AckedBy  string    `json:"acked_by,omitempty"`
	Resolved bool      `json:"resolved"`
}

func (h Staff) List(w http.ResponseWriter, r *http.Request) {
	alerts, err := h.Alerts.ActiveAlerts(r.Context())
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	out := make([]alertView, 0, len(alerts))
	for _, a := range alerts {
		out = append(out, alertView{ID: a.ID, Rule: a.Rule, Severity: string(a.Severity), Summary: a.Summary,
			OpenedAt: a.OpenedAt.UTC(), AckedBy: a.AckedBy, Resolved: !a.ResolvedAt.IsZero()})
	}
	httpx.WriteSuccess(w, r, http.StatusOK, out, "Alerts retrieved successfully")
}

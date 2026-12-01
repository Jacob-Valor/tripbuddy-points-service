package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/paperplanehq/tripbuddy-points-service/internal/auth"
	"github.com/paperplanehq/tripbuddy-points-service/internal/monitor"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
)

// Reports is what the internal route needs from monitor.Ingest.
type Reports interface {
	Report(ctx context.Context, r monitor.Report) (monitor.ReportResult, error)
}

// Internal serves POST /internal/v1/alerts: tripbuddy-backend reports an alert it detected
// (Tech stack §9.3, T15); auth.RequireSigned verifies it with ADMIN_SECRET. cmd/monitor delivers it.
type Internal struct {
	Reports Reports
	Log     *slog.Logger
}

type reportBody struct {
	Rule    string `json:"rule"`
	State   string `json:"state"`
	Subject string `json:"subject"`
	Summary string `json:"summary"`
}

type reportView struct {
	AlertID     int64  `json:"alert_id,omitempty"`
	Rule        string `json:"rule"`
	Fingerprint string `json:"fingerprint"`
	Severity    string `json:"severity"`
	Playbook    string `json:"playbook"`
	Outcome     string `json:"outcome"`
}

func (h Internal) Post(w http.ResponseWriter, r *http.Request) {
	var body reportBody
	dec := json.NewDecoder(bytes.NewReader(auth.SignedBody(r.Context())))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		httpx.Fail(w, r, h.Log, apperr.Validation("Body must be {rule, state, subject, summary}"))
		return
	}
	res, err := h.Reports.Report(r.Context(), monitor.Report{Rule: body.Rule, State: body.State, Subject: body.Subject, Summary: body.Summary})
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	// The summary is not logged: it is the caller's free text.
	h.Log.InfoContext(r.Context(), "alert reported",
		slog.String("request_id", httpx.RequestID(r.Context())), slog.String("fingerprint", res.Fingerprint),
		slog.String("severity", string(res.Severity)), slog.String("outcome", res.Outcome), slog.Int64("alert_id", res.AlertID))
	httpx.WriteSuccess(w, r, http.StatusOK, reportView{AlertID: res.AlertID, Rule: res.Rule, Fingerprint: res.Fingerprint,
		Severity: string(res.Severity), Playbook: res.Playbook, Outcome: res.Outcome}, "Alert recorded")
}

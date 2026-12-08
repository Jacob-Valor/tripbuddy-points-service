// Package handler is the report's staff routes (cmd/admin, behind auth.StaffGuard): stored monthly
// runs (cmd/report makes them) and sponsor statements.
package handler

import (
	"context"
	"encoding/hex"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
	"github.com/paperplanehq/tripbuddy-points-service/internal/report"
)

type Reports interface {
	List(ctx context.Context) ([]report.Run, error)
	Get(ctx context.Context, month time.Time) (report.Run, bool, error)
}

// Statements builds sponsor statements (report.Statements, intent 0033).
type Statements interface {
	Sponsor(ctx context.Context, sid string, month time.Time) (report.Statement, error)
}

type Staff struct {
	Reports    Reports
	Statements Statements
	Log        *slog.Logger
}

type statementView struct {
	SponsorID   string    `json:"sponsor_id"`
	Month       string    `json:"month"`
	From        time.Time `json:"from"`
	To          time.Time `json:"to"`
	OpeningHeld int64     `json:"opening_held"`
	Given       int64     `json:"given"`
	Returned    int64     `json:"returned"`
	Redeemed    int64     `json:"redeemed"`
	Expired     int64     `json:"expired"`
	TakenBack   int64     `json:"taken_back"`
	ClosingHeld int64     `json:"closing_held"`
}

// SponsorStatement is one sponsor's statement for a finished Lao month (?month=YYYY-MM).
func (h Staff) SponsorStatement(w http.ResponseWriter, r *http.Request) {
	month, err := time.Parse("2006-01", r.URL.Query().Get("month"))
	if err != nil {
		httpx.Fail(w, r, h.Log, apperr.Validation("month must be YYYY-MM"))
		return
	}
	// chi hands over the raw path segment when the client escaped it (RawPath).
	sid, err := url.PathUnescape(chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, r, h.Log, apperr.Validation("sponsor id is not a valid path segment"))
		return
	}
	st, err := h.Statements.Sponsor(r.Context(), sid, month)
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, statementView{
		SponsorID: st.SponsorID, Month: st.Month.Format("2006-01"), From: st.From, To: st.To,
		OpeningHeld: st.OpeningHeld, Given: st.Given, Returned: st.Returned, Redeemed: st.Redeemed,
		Expired: st.Expired, TakenBack: st.TakenBack, ClosingHeld: st.ClosingHeld,
	}, "Sponsor statement retrieved successfully")
}

type reportView struct {
	Month      string    `json:"month"`
	SHA256     string    `json:"sha256"`
	Rows       int       `json:"rows"`
	Closing    int64     `json:"closing"`
	Difference int64     `json:"difference"`
	Alert      bool      `json:"growth_alert"`
	CreatedAt  time.Time `json:"created_at"`
	CreatedBy  string    `json:"created_by"`
}

func (h Staff) List(w http.ResponseWriter, r *http.Request) {
	runs, err := h.Reports.List(r.Context())
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	out := make([]reportView, 0, len(runs))
	for _, run := range runs {
		out = append(out, reportView{Month: run.Month.Format("2006-01"), SHA256: hex.EncodeToString(run.SHA256), Rows: run.Rows,
			Closing: run.Closing, Difference: run.Difference, Alert: run.Alert, CreatedAt: run.CreatedAt, CreatedBy: run.CreatedBy})
	}
	httpx.WriteSuccess(w, r, http.StatusOK, out, "Reports retrieved successfully")
}

// Download serves the stored CSV byte for byte; X-Content-SHA256 lets finance check the file they
// sign off is the one the job stored.
func (h Staff) Download(w http.ResponseWriter, r *http.Request) {
	raw := chi.URLParam(r, "month")
	month, err := time.Parse("2006-01", raw)
	if err != nil {
		httpx.Fail(w, r, h.Log, apperr.Validation("month must be YYYY-MM"))
		return
	}
	run, ok, err := h.Reports.Get(r.Context(), month)
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	if !ok {
		httpx.Fail(w, r, h.Log, apperr.New(apperr.NotFound, "NOT_FOUND", "No report for this month yet"))
		return
	}
	hd := w.Header()
	hd.Set("Content-Type", "text/csv; charset=utf-8")
	hd.Set("Content-Disposition", `attachment; filename="buddy-points-outstanding-`+raw+`.csv"`)
	hd.Set("Content-Length", strconv.Itoa(len(run.CSV)))
	hd.Set("X-Content-SHA256", hex.EncodeToString(run.SHA256))
	hd.Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(run.CSV)
}

package adminapi

import (
	"encoding/hex"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
)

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

func (s *server) listReports(w http.ResponseWriter, r *http.Request) {
	runs, err := s.Reports.List(r.Context())
	if err != nil {
		httpx.Fail(w, r, s.Log, err)
		return
	}
	out := make([]reportView, 0, len(runs))
	for _, run := range runs {
		out = append(out, reportView{Month: run.Month.Format("2006-01"), SHA256: hex.EncodeToString(run.SHA256), Rows: run.Rows,
			Closing: run.Closing, Difference: run.Difference, Alert: run.Alert, CreatedAt: run.CreatedAt, CreatedBy: run.CreatedBy})
	}
	httpx.WriteSuccess(w, r, http.StatusOK, out, "Reports retrieved successfully")
}

// downloadReport serves the stored CSV byte for byte; X-Content-SHA256 lets finance check the file
// they sign off is the one the job stored.
func (s *server) downloadReport(w http.ResponseWriter, r *http.Request) {
	raw := chi.URLParam(r, "month")
	month, err := time.Parse("2006-01", raw)
	if err != nil {
		httpx.Fail(w, r, s.Log, apperr.Validation("month must be YYYY-MM"))
		return
	}
	run, ok, err := s.Reports.Get(r.Context(), month)
	if err != nil {
		httpx.Fail(w, r, s.Log, err)
		return
	}
	if !ok {
		httpx.Fail(w, r, s.Log, apperr.New(apperr.NotFound, "NOT_FOUND", "No report for this month yet"))
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/csv; charset=utf-8")
	h.Set("Content-Disposition", `attachment; filename="buddy-points-outstanding-`+raw+`.csv"`)
	h.Set("Content-Length", strconv.Itoa(len(run.CSV)))
	h.Set("X-Content-SHA256", hex.EncodeToString(run.SHA256))
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(run.CSV)
}

package staff_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/report"
)

var novRun = report.Run{Month: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), CSV: []byte("section,line,points,lak\n"),
	SHA256: []byte{0xab, 0xcd}, Rows: 1, Closing: 1225, CreatedAt: now, CreatedBy: "report-job"}

type reports struct{ err error }

func (s reports) List(context.Context) ([]report.Run, error) {
	r := novRun
	r.CSV = nil
	return []report.Run{r}, s.err
}

func (s reports) Get(_ context.Context, month time.Time) (report.Run, bool, error) {
	if s.err != nil {
		return report.Run{}, false, s.err
	}
	if month.Equal(novRun.Month) {
		return novRun, true, nil
	}
	return report.Run{}, false, nil
}

func download(t *testing.T, path, token string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	res := httptest.NewRecorder()
	newRouter(&fake{}).ServeHTTP(res, req)
	return res
}

func TestReportDownloadNeedsPermission(t *testing.T) {
	for _, path := range []string{"/api/v1/admin/reports", "/api/v1/admin/reports/2026-11.csv"} {
		if res := download(t, path, "reader"); res.Code != http.StatusForbidden {
			t.Errorf("%s as reader: %d", path, res.Code)
		}
	}
}

func TestReportCSVDownload(t *testing.T) {
	res := download(t, "/api/v1/admin/reports/2026-11.csv", "full")
	if res.Code != http.StatusOK || res.Body.String() != string(novRun.CSV) {
		t.Fatalf("%d %q", res.Code, res.Body.String())
	}
	if ct := res.Header().Get("Content-Type"); ct != "text/csv; charset=utf-8" {
		t.Errorf("content type = %q", ct)
	}
	if cd := res.Header().Get("Content-Disposition"); cd != `attachment; filename="buddy-points-outstanding-2026-11.csv"` {
		t.Errorf("disposition = %q", cd)
	}
	if res.Header().Get("X-Content-SHA256") != "abcd" {
		t.Errorf("sha header = %q", res.Header().Get("X-Content-SHA256"))
	}
	for path, want := range map[string]int{"/api/v1/admin/reports/2026-10.csv": 404, "/api/v1/admin/reports/2026-1.csv": 422} {
		if res := download(t, path, "full"); res.Code != want {
			t.Errorf("%s: %d, want %d", path, res.Code, want)
		}
	}
}

func TestReportList(t *testing.T) {
	status, env := call(t, newRouter(&fake{}), http.MethodGet, "/api/v1/admin/reports", "full", "")
	if status != http.StatusOK {
		t.Fatalf("%d %v", status, env)
	}
	row := env["data"].([]any)[0].(map[string]any)
	if row["month"] != "2026-11" || row["sha256"] != "abcd" || row["closing"] != float64(1225) {
		t.Errorf("row = %v", row)
	}
}

// statementMoves is the sponsor statement store: October's S_cola numbers.
type statementMoves struct{}

func (statementMoves) SponsorMoves(context.Context, string, time.Time, time.Time) (report.StatementMoves, error) {
	return report.StatementMoves{HeldAtStart: 30, HeldAtEnd: 11, Given: 27, Returned: 4, Redeemed: 20, Expired: 25, TakenBack: 5}, nil
}

// The sponsor statement needs bp.report, a sponsor id and a finished Lao month (now is 24 Nov).
func TestSponsorStatementRoute(t *testing.T) {
	const path = "/api/v1/admin/sponsors/s_cola/statement?month=2026-10"
	if status, env := call(t, newRouter(&fake{}), http.MethodGet, path, "reader", ""); status != http.StatusForbidden {
		t.Fatalf("as reader: %d %v", status, env)
	}
	status, env := call(t, newRouter(&fake{}), http.MethodGet, path, "full", "")
	if status != http.StatusOK {
		t.Fatalf("%d %v", status, env)
	}
	want := map[string]any{"sponsor_id": "s_cola", "month": "2026-10", "from": "2026-09-30T17:00:00Z", "to": "2026-10-31T17:00:00Z",
		"opening_held": float64(30), "given": float64(27), "returned": float64(4), "redeemed": float64(20), "expired": float64(25),
		"taken_back": float64(5), "closing_held": float64(11)}
	data := env["data"].(map[string]any)
	for k, v := range want {
		if data[k] != v {
			t.Errorf("%s = %v, want %v", k, data[k], v)
		}
	}
	// An escaped id is the same sponsor: chi passes the raw segment, the handler unescapes it.
	if status, env := call(t, newRouter(&fake{}), http.MethodGet, "/api/v1/admin/sponsors/s%5Fcola/statement?month=2026-10", "full", ""); status != http.StatusOK ||
		env["data"].(map[string]any)["sponsor_id"] != "s_cola" {
		t.Errorf("escaped id: %d %v", status, env)
	}
	for p, code := range map[string]string{
		"/api/v1/admin/sponsors/s_cola/statement?month=2026-11":   "MONTH_NOT_FINISHED",
		"/api/v1/admin/sponsors/s_cola/statement?month=2026-1":    "VALIDATION_ERROR",
		"/api/v1/admin/sponsors/s_cola/statement":                 "VALIDATION_ERROR",
		"/api/v1/admin/sponsors/s%3Acola/statement?month=2026-10": "VALIDATION_ERROR",
	} {
		status, env := call(t, newRouter(&fake{}), http.MethodGet, p, "full", "")
		if got := env["error"].(map[string]any)["code"]; status != http.StatusUnprocessableEntity || got != code {
			t.Errorf("%s: %d %v, want 422 %s", p, status, got, code)
		}
	}
}

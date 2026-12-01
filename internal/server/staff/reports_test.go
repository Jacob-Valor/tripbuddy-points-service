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

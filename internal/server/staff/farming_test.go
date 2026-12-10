package staff_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/report"
)

// farmingStore answers the window it was asked for: pairs only for the 60 Lao days before Monday
// 23 Nov 2026 (23 Sep 17:00 UTC to 22 Nov 17:00 UTC).
type farmingStore struct{}

var farmingFrom, farmingTo = time.Date(2026, 9, 23, 17, 0, 0, 0, time.UTC), time.Date(2026, 11, 22, 17, 0, 0, 0, time.UTC)

func (farmingStore) FarmingPairs(_ context.Context, from, to time.Time, minTotal, share int64) ([]report.FarmingPair, error) {
	if !from.Equal(farmingFrom) || !to.Equal(farmingTo) || minTotal != 4 || share != 50 {
		return nil, nil
	}
	return []report.FarmingPair{
		{UserID: "u-1", VendorID: "v-cafe", Redemptions: 3, UserRedemptions: 4},
		{UserID: "u-2", VendorID: "v-cafe", Redemptions: 4, UserRedemptions: 4, OnStaffList: true},
	}, nil
}

func (farmingStore) LinkedAccounts(_ context.Context, users []string) ([]report.LinkedAccount, error) {
	return []report.LinkedAccount{{UserID: "u-1", LinkedUserID: "u-staff", SameDevice: true, StaffVendors: []string{"v-cafe"}}}, nil
}

// The farming report needs bp.report; without ?week it is the latest Monday (now is Tue 24 Nov).
func TestFarmingReportRoute(t *testing.T) {
	const path = "/api/v1/admin/reports/farming"
	if status, env := call(t, newRouter(&fake{}), http.MethodGet, path, "reader", ""); status != http.StatusForbidden {
		t.Fatalf("as reader: %d %v", status, env)
	}
	for _, p := range []string{path, path + "?week=2026-11-23"} {
		status, env := call(t, newRouter(&fake{}), http.MethodGet, p, "report", "")
		if status != http.StatusOK {
			t.Fatalf("%s: %d %v", p, status, env)
		}
		data := env["data"].(map[string]any)
		if data["week"] != "2026-11-23" || data["from"] != "2026-09-23T17:00:00Z" || data["to"] != "2026-11-22T17:00:00Z" ||
			data["window_days"] != float64(60) || data["min_redemptions"] != float64(4) || data["min_share_percent"] != float64(50) {
			t.Fatalf("%s: %v", p, data)
		}
		rows := data["rows"].([]any)
		if len(rows) != 2 {
			t.Fatalf("rows %v", rows)
		}
		first, second := rows[0].(map[string]any), rows[1].(map[string]any)
		if first["user_id"] != "u-2" || first["share_permille"] != float64(1000) || first["on_staff_list"] != true ||
			len(first["linked_accounts"].([]any)) != 0 || first["linked_total"] != float64(0) {
			t.Errorf("first row %v", first)
		}
		link := second["linked_accounts"].([]any)[0].(map[string]any)
		if second["user_id"] != "u-1" || second["share_permille"] != float64(750) || second["linked_total"] != float64(1) ||
			link["user_id"] != "u-staff" || link["same_device"] != true || link["same_phone"] != false || link["vendor_staff"] != true {
			t.Errorf("second row %v", second)
		}
	}
	for p, code := range map[string]string{
		path + "?week=2026-11-24": "VALIDATION_ERROR", // a Tuesday
		path + "?week=2026-11-2":  "VALIDATION_ERROR",
		path + "?week=2026-11-30": "WEEK_NOT_STARTED",
	} {
		status, env := call(t, newRouter(&fake{}), http.MethodGet, p, "report", "")
		if got := env["error"].(map[string]any)["code"]; status != http.StatusUnprocessableEntity || got != code {
			t.Errorf("%s: %d %v, want 422 %s", p, status, got, code)
		}
	}
}

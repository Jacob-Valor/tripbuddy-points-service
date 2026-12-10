package staff_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
	"github.com/paperplanehq/tripbuddy-points-service/internal/server/staff"
)

// userRecordsFake is the storage port behind a real ledger.UserStatuses.
type userRecordsFake struct {
	byUser map[string]ledger.UserRecord
	err    error
}

func (f *userRecordsFake) UserRecord(_ context.Context, userID string, _ time.Time) (ledger.UserRecord, error) {
	return f.byUser[userID], f.err
}

func day(s string) time.Time {
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return d
}

func statusData(t *testing.T, h http.Handler, token, userID string) (int, map[string]any) {
	t.Helper()
	status, env := call(t, h, http.MethodGet, "/api/v1/admin/users/"+userID+"/status", token, "")
	data, _ := env["data"].(map[string]any)
	if status == http.StatusOK && data == nil {
		t.Fatalf("no data: %v", env)
	}
	return status, data
}

// TestUserStatusRoute (intent 0057): bp.read only; 404 when points holds nothing of the user; each
// absent section is null; a store error is the store's status.
func TestUserStatusRoute(t *testing.T) {
	requested := now.Add(-48 * time.Hour)
	f := &fake{records: userRecordsFake{byUser: map[string]ledger.UserRecord{
		"u-ban": {Ban: &ledger.BanRecord{Banned: true, Version: 7, RecordedAt: now.Add(-time.Hour)}},
		"u-all": {
			Ban:         &ledger.BanRecord{Banned: false, Version: 8, RecordedAt: now},
			Eligibility: &ledger.EligibilityRecord{CanEarn: false, Reason: "vendor_member", Version: 2, RecordedAt: now},
			Deletion:    &ledger.DeletionRecord{Pending: true, RequestedAt: &requested, Version: 3, RecordedAt: now},
			Age:         &ledger.AgeRecord{Version: 1, RecordedAt: now},
			Member:      &ledger.TestGroupMember{RunID: 4, InTest: true, AssignedAt: now.Add(-24 * time.Hour)},
			LatestRun:   &ledger.TestGroupRun{ID: 4, Running: true},
			Wallet:      &ledger.Wallet{Balance: 30},
			Locked:      50,
		},
	}}}
	h := newRouter(f)

	for _, tok := range []string{"report", "adjuster"} {
		if status, env := call(t, h, http.MethodGet, "/api/v1/admin/users/u-ban/status", tok, ""); status != http.StatusForbidden || errCode(env) != "FORBIDDEN" {
			t.Errorf("%s: %d %v", tok, status, env)
		}
	}
	if status, env := call(t, h, http.MethodGet, "/api/v1/admin/users/u-ban/status", "", ""); status != http.StatusUnauthorized {
		t.Errorf("no token: %d %v", status, env)
	}
	if status, env := call(t, h, http.MethodGet, "/api/v1/admin/users/nobody/status", "reader", ""); status != http.StatusNotFound || errCode(env) != "NOT_FOUND" {
		t.Errorf("unknown user: %d %v", status, env)
	}

	status, data := statusData(t, h, "reader", "u-ban")
	ban, _ := data["ban"].(map[string]any)
	if status != http.StatusOK || ban["banned"] != true || ban["version"] != float64(7) || data["user_id"] != "u-ban" {
		t.Errorf("ban: %d %v", status, data)
	}
	for _, k := range []string{"earn_eligibility", "deletion", "age", "test_group", "wallet"} {
		if v, ok := data[k]; !ok || v != nil {
			t.Errorf("%s = %v, want null", k, v)
		}
	}

	_, data = statusData(t, h, "reader", "u-all")
	del, _ := data["deletion"].(map[string]any)
	if del["pending"] != true || del["forfeit_due_at"] != requested.Add(30*24*time.Hour).Format(time.RFC3339) || del["grace_days"] != float64(30) {
		t.Errorf("deletion = %v", del)
	}
	if age, _ := data["age"].(map[string]any); age["known"] != false || age["is_13_plus"] != nil || age["turns_13_on"] != nil {
		t.Errorf("unknown age = %v", age)
	}
	if tg, _ := data["test_group"].(map[string]any); tg["withheld_now"] != true || tg["run_running"] != true ||
		tg["withheld_until"] != now.Add(-24*time.Hour+90*24*time.Hour).Format(time.RFC3339) {
		t.Errorf("test group = %v", tg)
	}
	if w, _ := data["wallet"].(map[string]any); w["balance"] != float64(30) || w["locked"] != float64(30) || w["spendable"] != float64(0) {
		t.Errorf("wallet = %v", w)
	}
	if el, _ := data["earn_eligibility"].(map[string]any); el["can_earn"] != false || el["reason"] != "vendor_member" {
		t.Errorf("eligibility = %v", el)
	}

	f.records.err = apperr.NewBusy(context.DeadlineExceeded)
	if status, env := call(t, h, http.MethodGet, "/api/v1/admin/users/u-ban/status", "reader", ""); status != http.StatusServiceUnavailable {
		t.Errorf("busy: %d %v", status, env)
	}
}

// TestUserStatusAgeOnLaoDate: the 13+ and 18+ flags change at Lao midnight (17:00 UTC the day
// before), never at UTC midnight.
func TestUserStatusAgeOnLaoDate(t *testing.T) {
	f := &fake{records: userRecordsFake{byUser: map[string]ledger.UserRecord{
		"teen": {Age: &ledger.AgeRecord{Version: 1, Age: earn.Age{Known: true, Turns13On: day("2026-11-24"), Turns18On: day("2031-11-24")}}},
	}}}
	laoMidnight := time.Date(2026, 11, 23, 17, 0, 0, 0, time.UTC)
	cases := []struct {
		at      time.Time
		laoDate string
		is13    bool
	}{
		{laoMidnight.Add(-time.Second), "2026-11-23", false},
		{laoMidnight, "2026-11-24", true}, // still 2026-11-23 in UTC
		{time.Date(2026, 11, 24, 23, 0, 0, 0, time.UTC), "2026-11-25", true},
	}
	for _, c := range cases {
		h := newRouterAt(f, staff.StaffAuth{StepUpMaxAge: 5 * time.Minute}, func() time.Time { return c.at })
		status, data := statusData(t, h, "reader", "teen")
		age, _ := data["age"].(map[string]any)
		if status != http.StatusOK || data["lao_date"] != c.laoDate || age["is_13_plus"] != c.is13 || age["is_18_plus"] != false ||
			age["turns_13_on"] != "2026-11-24" || age["turns_18_on"] != "2031-11-24" {
			t.Errorf("at %s: %d %v", c.at, status, data)
		}
	}
}

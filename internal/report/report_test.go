package report_test

import (
	"context"
	"crypto/sha256"
	"encoding/csv"
	"strings"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/report"
)

var nov = time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
var runAt = time.Date(2026, 12, 2, 2, 0, 0, 0, time.UTC)

func facts() report.Facts {
	return report.Facts{
		Month: nov,
		Movement: report.Movement{
			Opening: 1000, EarnedDaily: 300, EarnedCreate: 200, EarnedVisit: 50, EarnedPlay: 0, EarnedAdmin: 100,
			Refunded: 20, Spent: -400, TakenBack: -30, AdminDebits: -10, Expired: -5, Closing: 1225,
			ClosingLocked: 225, WrittenOff: 15,
		},
		Funders:         []report.Funder{{FundedBy: "tripbuddy", NetCredits: 3000}, {FundedBy: "sponsor:s1", NetCredits: 1000}},
		ExpiringSoon:    40,
		PrevClosings:    []int64{900, 1000}, // September, October
		CacheDifference: 0,
		Vendors:         report.VendorPayables{Opening: 100_000, Owed: 45_000, Paid: -100_000, Refunded: 5_000, Closing: 50_000, Held: 10_000, Unposted: 0},
	}
}

func line(t *testing.T, run report.Run, section, name string) (string, string) {
	t.Helper()
	rows, err := csv.NewReader(strings.NewReader(string(run.CSV))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r[0] == section && r[1] == name {
			return r[2], r[3]
		}
	}
	t.Fatalf("no %s/%s in\n%s", section, name, run.CSV)
	return "", ""
}

func TestMonthlyReportTotals(t *testing.T) {
	run := report.Build(facts(), report.Default, runAt, "report-job")
	if run.Difference != 0 || run.Closing != 1225 || !run.Month.Equal(nov) || run.CreatedBy != "report-job" {
		t.Fatalf("run = %+v", run)
	}
	checks := []struct{ section, name, points, lak string }{
		{"movement", "opening", "1000", "10000"},
		{"movement", "earned_create", "200", "2000"},
		{"movement", "spent", "-400", "-4000"},
		{"movement", "closing", "1225", "12250"},
		{"movement", "difference", "0", "0"},
		{"written_off", "written_off", "15", "150"},
		{"closing_split", "locked", "225", "2250"},
		{"closing_split", "spendable", "1000", "10000"},
		{"funded_by_estimate", "tripbuddy", "919", "9190"}, // 1225 × 3000/4000 rounded
		{"funded_by_estimate", "sponsor:s1", "306", "3060"},
		{"value", "face_value", "1225", "12250"},
		{"value", "expected_cash_cost", "1225", "5880"}, // 12250 × 60% × 80% × 100% (Phase 1a)
		{"expiry", "expiring_within_3_months", "40", "400"},
		{"expiry", "expired_this_month", "5", "50"},
		{"trend", "2026-09", "900", "9000"},
		{"trend", "2026-10", "1000", "10000"},
		{"trend", "2026-11", "1225", "12250"},
		{"check", "cache_difference", "0", "0"},
		// Vendor payables (intent 0026): LAK only, points 0, adding up on their own.
		{"vendor_payables", "opening", "0", "100000"},
		{"vendor_payables", "owed", "0", "45000"},
		{"vendor_payables", "paid", "0", "-100000"},
		{"vendor_payables", "refunded", "0", "5000"},
		{"vendor_payables", "closing", "0", "50000"},
		{"vendor_payables", "difference", "0", "0"},
		{"vendor_payables", "held_in_dispute", "0", "10000"},
		{"check", "vendor_unposted", "0", "0"},
	}
	for _, c := range checks {
		p, l := line(t, run, c.section, c.name)
		if p != c.points || l != c.lak {
			t.Errorf("%s/%s = %s, %s; want %s, %s", c.section, c.name, p, l, c.points, c.lak)
		}
	}
	sum := sha256.Sum256(run.CSV)
	if string(run.SHA256) != string(sum[:]) || run.Rows < len(checks) {
		t.Errorf("sha/rows = %x %d", run.SHA256, run.Rows)
	}
}

func TestMonthlyReportEmptyMonth(t *testing.T) {
	run := report.Build(report.Facts{Month: nov, PrevClosings: []int64{0, 0}}, report.Default, runAt, "report-job")
	if run.Difference != 0 || run.Closing != 0 || run.Alert {
		t.Fatalf("run = %+v", run)
	}
	if p, _ := line(t, run, "movement", "closing"); p != "0" {
		t.Errorf("closing = %s", p)
	}
	if !strings.HasPrefix(string(run.CSV), "section,line,points,lak\n") {
		t.Errorf("header = %q", strings.SplitN(string(run.CSV), "\n", 2)[0])
	}
}

func TestMovementDifferenceIsReported(t *testing.T) {
	f := facts()
	f.Movement.Closing += 7 // an entry type the movement lines do not know
	run := report.Build(f, report.Default, runAt, "report-job")
	if run.Difference != 7 {
		t.Errorf("difference = %d", run.Difference)
	}
}

func TestGrowthAlert(t *testing.T) {
	big := func(prev, closing int64) report.Facts {
		f := report.Facts{Month: nov, PrevClosings: []int64{0, prev}}
		f.Movement.Opening, f.Movement.Closing = closing, closing
		return f
	}
	cases := []struct {
		name          string
		prev, closing int64
		alert         bool
	}{
		{"grew 25% above the floor", 1_000_000, 1_250_000, true}, // 12.5 M LAK
		{"grew 20% exactly", 1_000_000, 1_200_000, false},        // not more than 20%
		{"grew 50% under the floor", 400_000, 600_000, false},    // 6 M LAK
		{"first month above the floor", 0, 1_100_000, true},      // from nothing
		{"shrank", 2_000_000, 1_500_000, false},
	}
	for _, c := range cases {
		if got := report.Build(big(c.prev, c.closing), report.Default, runAt, "job").Alert; got != c.alert {
			t.Errorf("%s: alert = %v", c.name, got)
		}
	}
}

// memStore answers Movement with the closing stored under the month's first instant (t0) and
// counts the runs it saves.
type memStore struct {
	runs     map[time.Time]report.Run
	closings map[time.Time]int64
	saves    int
}

func (m *memStore) Movement(_ context.Context, t0, _ time.Time) (report.Movement, error) {
	c := m.closings[t0]
	return report.Movement{Opening: c, Closing: c}, nil
}
func (m *memStore) Funders(context.Context, time.Time) ([]report.Funder, error) { return nil, nil }
func (m *memStore) CacheAndExpiry(context.Context, time.Time) (int64, int64, error) {
	return 0, 0, nil
}
func (m *memStore) Save(_ context.Context, r report.Run) (report.Run, error) {
	m.saves++
	m.runs[r.Month] = r
	return r, nil
}
func (m *memStore) Get(_ context.Context, month time.Time) (report.Run, bool, error) {
	r, ok := m.runs[month]
	return r, ok, nil
}
func (m *memStore) List(context.Context) ([]report.Run, error) { return nil, nil }
func (m *memStore) VendorPayables(context.Context, time.Time, time.Time) (report.VendorPayables, error) {
	return report.VendorPayables{Opening: 50_000, Owed: 20_000, Paid: -50_000, Closing: 20_000}, nil
}

// A stored run is final, so a month that has not ended yet must never be stored.
func TestMonthlyRefusesUnfinishedMonth(t *testing.T) {
	st := &memStore{runs: map[time.Time]report.Run{}}
	lastHour := time.Date(2026, 11, 30, 16, 30, 0, 0, time.UTC) // 23:30 on 30 Nov in Vientiane
	svc := report.NewService(st, report.Default, func() time.Time { return lastHour })
	if _, err := svc.Monthly(context.Background(), nov, "report-job"); err == nil || len(st.runs) != 0 {
		t.Fatalf("unfinished month stored: %v, runs = %d", err, len(st.runs))
	}
}

// Monthly reads each month on its Lao bounds, puts the two months before it on the trend oldest
// first, stores the run once, and hands back the stored run afterwards without building again.
func TestMonthlyBuildsOnceWithTrend(t *testing.T) {
	start := func(m time.Month) time.Time {
		s, _ := earn.LaoMonthBounds(time.Date(2026, m, 1, 0, 0, 0, 0, time.UTC))
		return s
	}
	st := &memStore{runs: map[time.Time]report.Run{}, closings: map[time.Time]int64{
		start(time.September): 900, start(time.October): 1000, start(time.November): 1100,
	}}
	svc := report.NewService(st, report.Default, func() time.Time { return runAt })

	run, err := svc.Monthly(context.Background(), nov, "report-job")
	if err != nil {
		t.Fatal(err)
	}
	if run.Closing != 1100 || run.CreatedBy != "report-job" || st.saves != 1 {
		t.Fatalf("run = closing %d by %q, saves %d", run.Closing, run.CreatedBy, st.saves)
	}
	for _, line := range []string{"trend,2026-09,900,", "trend,2026-10,1000,", "trend,2026-11,1100,", "vendor_payables,owed,0,20000"} {
		if !strings.Contains(string(run.CSV), line) {
			t.Errorf("csv lacks %q:\n%s", line, run.CSV)
		}
	}

	again, err := svc.Monthly(context.Background(), nov, "someone-else")
	if err != nil || st.saves != 1 || again.CreatedBy != "report-job" {
		t.Errorf("second call: by %q, saves %d, %v; want the stored run", again.CreatedBy, st.saves, err)
	}
}

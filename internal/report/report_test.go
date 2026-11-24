package report_test

import (
	"context"
	"crypto/sha256"
	"encoding/csv"
	"strings"
	"testing"
	"time"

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
	}
}

// line returns the points and lak columns of section/line in the CSV.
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

func TestMonthBoundsAreLao(t *testing.T) {
	t0, t1 := report.MonthBounds(nov)
	if !t0.Equal(time.Date(2026, 10, 31, 17, 0, 0, 0, time.UTC)) || !t1.Equal(time.Date(2026, 11, 30, 17, 0, 0, 0, time.UTC)) {
		t.Errorf("bounds = %v, %v", t0, t1)
	}
	// 1 Dec 02:00 in Vientiane is still 30 Nov in UTC: the previous Lao month is November.
	if got := report.PreviousMonth(time.Date(2026, 11, 30, 19, 0, 0, 0, time.UTC)); !got.Equal(nov) {
		t.Errorf("previous month = %v", got)
	}
}

// memStore is a report.Store over fixed facts that records saves.
type memStore struct {
	runs  map[time.Time]report.Run
	facts report.Facts
}

func (m *memStore) Movement(_ context.Context, t0, _ time.Time) (report.Movement, error) {
	if t0.Equal(time.Date(2026, 10, 31, 17, 0, 0, 0, time.UTC)) {
		return m.facts.Movement, nil
	}
	return report.Movement{Closing: 1000}, nil
}
func (m *memStore) Funders(context.Context, time.Time) ([]report.Funder, error) {
	return m.facts.Funders, nil
}
func (m *memStore) CacheAndExpiry(context.Context, time.Time) (int64, int64, error) {
	return 0, m.facts.ExpiringSoon, nil
}
func (m *memStore) Save(_ context.Context, r report.Run) (report.Run, bool, error) {
	if old, ok := m.runs[r.Month]; ok {
		return old, false, nil
	}
	m.runs[r.Month] = r
	return r, true, nil
}
func (m *memStore) Get(_ context.Context, month time.Time) (report.Run, bool, error) {
	r, ok := m.runs[month]
	return r, ok, nil
}
func (m *memStore) List(context.Context) ([]report.Run, error) { return nil, nil }

func TestReportRunIsNotOverwritten(t *testing.T) {
	st := &memStore{runs: map[time.Time]report.Run{}, facts: facts()}
	svc := report.NewService(st, report.Default, func() time.Time { return runAt })
	first, err := svc.Monthly(context.Background(), nov, "report-job")
	if err != nil {
		t.Fatal(err)
	}
	st.facts.Movement.Closing = 99_999 // the ledger moved on; the signed-off run must not change
	again, err := svc.Monthly(context.Background(), nov, "someone-else")
	if err != nil {
		t.Fatal(err)
	}
	if string(again.SHA256) != string(first.SHA256) || again.CreatedBy != "report-job" {
		t.Errorf("run replaced: %+v", again)
	}
	if p, _ := line(t, first, "trend", "2026-10"); p != "1000" {
		t.Errorf("trend from store = %s", p)
	}
}

// A stored run is final, so a month that has not ended yet must never be stored.
func TestMonthlyRefusesUnfinishedMonth(t *testing.T) {
	st := &memStore{runs: map[time.Time]report.Run{}, facts: facts()}
	lastHour := time.Date(2026, 11, 30, 16, 30, 0, 0, time.UTC) // 23:30 on 30 Nov in Vientiane
	svc := report.NewService(st, report.Default, func() time.Time { return lastHour })
	if _, err := svc.Monthly(context.Background(), nov, "report-job"); err == nil || len(st.runs) != 0 {
		t.Fatalf("unfinished month stored: %v, runs = %d", err, len(st.runs))
	}
}

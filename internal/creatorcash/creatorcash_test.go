package creatorcash_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/creatorcash"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

func day(s string) time.Time {
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return d
}

var defaults = creatorcash.RateSettings{ReelRatePer1000: "5000", ReelFloorPer1000: "3000", PhotoRate: "1.25", PhotoFloor: "0.75", MonthlyCap: 2_000_000}

func rates(t *testing.T) creatorcash.Rates {
	t.Helper()
	r, err := creatorcash.NewRates(defaults)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// 2027-01-06 00:30 in Vientiane: 5 January is over.
var received = time.Date(2027, 1, 5, 17, 30, 0, 0, time.UTC)

func body(mod func(m map[string]any)) []byte {
	m := map[string]any{"post_id": "p_123", "user_id": "u_42", "metric": creatorcash.MetricReel, "quantity": 412,
		"earn_day": "2027-01-05", "posted_at": "2026-12-28T04:10:00Z", "revision": 1}
	if mod != nil {
		mod(m)
	}
	b, _ := json.Marshal(m)
	return b
}

func isInvalid(err error) bool {
	var e *apperr.Error
	return errors.As(err, &e) && e.Kind == apperr.Invalid
}

func TestValidateAccepts(t *testing.T) {
	v, err := creatorcash.Validate(body(nil), received)
	if err != nil {
		t.Fatal(err)
	}
	want := creatorcash.Count{PostID: "p_123", UserID: "u_42", Metric: creatorcash.MetricReel, Quantity: 412, EarnDay: day("2027-01-05"),
		PostedAt: time.Date(2026, 12, 28, 4, 10, 0, 0, time.UTC), Revision: 1}
	if v != want {
		t.Errorf("got %+v", v)
	}
	// Bounds, an offset other than Z, and the posting day itself.
	for name, mod := range map[string]func(map[string]any){
		"quantity 0":        func(m map[string]any) { m["quantity"] = 0 },
		"quantity max":      func(m map[string]any) { m["quantity"] = creatorcash.MaxQuantity },
		"post_id 128 bytes": func(m map[string]any) { m["post_id"] = strings.Repeat("p", 128) },
		"offset":            func(m map[string]any) { m["posted_at"] = "2027-01-05T06:00:00+07:00" },
		"photo":             func(m map[string]any) { m["metric"] = creatorcash.MetricPhoto },
		"unknown field":     func(m map[string]any) { m["source"] = "for-you" },
	} {
		if _, err := creatorcash.Validate(body(mod), received); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestValidateRejects(t *testing.T) {
	for name, mod := range map[string]func(map[string]any){
		"no post_id":         func(m map[string]any) { delete(m, "post_id") },
		"empty post_id":      func(m map[string]any) { m["post_id"] = "" },
		"post_id 129 bytes":  func(m map[string]any) { m["post_id"] = strings.Repeat("p", 129) },
		"no user_id":         func(m map[string]any) { m["user_id"] = "" },
		"bad metric":         func(m map[string]any) { m["metric"] = "reel_views_30s" },
		"negative quantity":  func(m map[string]any) { m["quantity"] = -1 },
		"quantity too big":   func(m map[string]any) { m["quantity"] = creatorcash.MaxQuantity + 1 },
		"fraction":           func(m map[string]any) { m["quantity"] = 1.5 },
		"quantity string":    func(m map[string]any) { m["quantity"] = "4" },
		"no quantity":        func(m map[string]any) { delete(m, "quantity") },
		"revision 0":         func(m map[string]any) { m["revision"] = 0 },
		"no revision":        func(m map[string]any) { delete(m, "revision") },
		"no posted_at":       func(m map[string]any) { delete(m, "posted_at") },
		"posted_at no zone":  func(m map[string]any) { m["posted_at"] = "2026-12-28T04:10:00" },
		"no earn_day":        func(m map[string]any) { delete(m, "earn_day") },
		"earn_day format":    func(m map[string]any) { m["earn_day"] = "05/01/2027" },
		"earn_day today":     func(m map[string]any) { m["earn_day"] = "2027-01-06" },
		"before posting day": func(m map[string]any) { m["earn_day"] = "2026-12-27" },
		"data not an object": nil,
	} {
		b := body(mod)
		if mod == nil {
			b = []byte(`[1]`)
		}
		if _, err := creatorcash.Validate(b, received); !isInvalid(err) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

// TestViewsVectors runs every contract vector through the real validation, received when the
// event was computed.
func TestViewsVectors(t *testing.T) {
	files, err := filepath.Glob("../../contracts/events/vectors/creator.views_qualified.*.json")
	if err != nil || len(files) < 5 {
		t.Fatalf("vectors: %v %v", files, err)
	}
	for _, f := range files {
		raw, err := os.ReadFile(f) //nolint:gosec // repo file from a fixed glob
		if err != nil {
			t.Fatal(err)
		}
		var v struct {
			Expect string `json:"expect"`
			Event  struct {
				Type       string          `json:"type"`
				OccurredAt time.Time       `json:"occurred_at"`
				Data       json.RawMessage `json:"data"`
			} `json:"event"`
		}
		if err := json.Unmarshal(raw, &v); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		_, err = creatorcash.Validate(v.Event.Data, v.Event.OccurredAt)
		got := "accepted"
		if err != nil {
			got = "VALIDATION_ERROR"
		}
		if got != v.Expect || v.Event.Type != "creator.views_qualified" {
			t.Errorf("%s: got %s (%v), want %s", filepath.Base(f), got, err, v.Expect)
		}
	}
}

func TestNewRatesDefaults(t *testing.T) {
	r := rates(t)
	if r.Reel != 50_000 || r.ReelFloor != 30_000 || r.Photo != 12_500 || r.PhotoFloor != 7_500 || r.Cap != 2_000_000 {
		t.Fatalf("rates %+v", r)
	}
	if r.Reel.String() != "5.0000" || r.Photo.String() != "1.2500" || r.PhotoFloor.String() != "0.7500" {
		t.Errorf("strings %s %s %s", r.Reel, r.Photo, r.PhotoFloor)
	}
	if n, d := r.FloorRatio(); n != 3 || d != 5 {
		t.Errorf("floor ratio %d/%d, want 3/5", n, d)
	}
	if r.For(creatorcash.MetricPhoto) != r.Photo || r.For(creatorcash.MetricReel) != r.Reel {
		t.Error("For picks the wrong rate")
	}
	for _, s := range []string{"5.0000", "0.7500", "99999999.9999"} {
		if p, err := creatorcash.ParseRate(s); err != nil || p.String() != s {
			t.Errorf("ParseRate(%s) = %v %v", s, p, err)
		}
	}
}

func TestNewRatesRejects(t *testing.T) {
	for name, mod := range map[string]func(*creatorcash.RateSettings){
		"reel rate 0":          func(s *creatorcash.RateSettings) { s.ReelRatePer1000, s.ReelFloorPer1000 = "0", "0" },
		"photo rate 0":         func(s *creatorcash.RateSettings) { s.PhotoRate, s.PhotoFloor = "0", "0" },
		"negative":             func(s *creatorcash.RateSettings) { s.PhotoRate = "-1.25" },
		"reel floor above":     func(s *creatorcash.RateSettings) { s.ReelFloorPer1000 = "5001" },
		"photo floor above":    func(s *creatorcash.RateSettings) { s.PhotoFloor = "1.26" },
		"5 decimals per view":  func(s *creatorcash.RateSettings) { s.ReelRatePer1000, s.ReelFloorPer1000 = "5000.05", "3000.03" },
		"5 decimals photo":     func(s *creatorcash.RateSettings) { s.PhotoRate = "1.25001" },
		"ratios differ":        func(s *creatorcash.RateSettings) { s.PhotoFloor = "0.70" },
		"not a number":         func(s *creatorcash.RateSettings) { s.PhotoRate = "1,25" },
		"exponent":             func(s *creatorcash.RateSettings) { s.PhotoRate = "1e2" },
		"too large":            func(s *creatorcash.RateSettings) { s.PhotoRate, s.PhotoFloor = "100000000", "60000000" },
		"cap 0":                func(s *creatorcash.RateSettings) { s.MonthlyCap = 0 },
		"empty reel rate":      func(s *creatorcash.RateSettings) { s.ReelRatePer1000 = "" },
		"reel rate fraction 1": func(s *creatorcash.RateSettings) { s.ReelRatePer1000 = "0.1" },
	} {
		s := defaults
		mod(&s)
		if _, err := creatorcash.NewRates(s); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// Equal ratios at other values are fine: 4 decimals per unit, the same 3/5.
	s := defaults
	s.ReelRatePer1000, s.ReelFloorPer1000, s.PhotoRate, s.PhotoFloor = "4500", "2700", "1.1", "0.66"
	if _, err := creatorcash.NewRates(s); err != nil {
		t.Errorf("equal ratios refused: %v", err)
	}
}

func TestAmountRoundsDown(t *testing.T) {
	r := rates(t)
	for _, c := range []struct {
		q    int64
		rate creatorcash.Rate
		want int64
	}{{412, r.Reel, 2060}, {3, r.Photo, 3}, {7, r.Photo, 8}, {1, r.PhotoFloor, 0}, {0, r.Reel, 0}, {1_000_000, r.Photo, 1_250_000}} {
		if got := creatorcash.Amount(c.q, c.rate); got != c.want {
			t.Errorf("Amount(%d, %s) = %d, want %d", c.q, c.rate, got, c.want)
		}
	}
}

func TestWindow(t *testing.T) {
	// 17:10 UTC on 31 Dec is 1 Jan in Vientiane: day 1 is 1 January.
	posted := time.Date(2026, 12, 31, 17, 10, 0, 0, time.UTC)
	for d, want := range map[string]bool{"2027-01-01": true, "2027-03-01": true, "2027-03-02": false, "2026-12-31": false} {
		if got := creatorcash.InWindow(day(d), posted); got != want {
			t.Errorf("%s: InWindow = %v (day %d)", d, got, creatorcash.DayNumber(day(d), posted))
		}
	}
}

func TestDecideOrder(t *testing.T) {
	for _, c := range []struct {
		paused, banned, eligible, window bool
		want                             string
	}{
		{true, true, false, false, creatorcash.OutcomePaused},
		{false, true, false, false, creatorcash.OutcomeUserBanned},
		{false, false, false, false, creatorcash.OutcomeNotEligible},
		{false, false, true, false, creatorcash.OutcomeOutsideWindow},
		{false, false, true, true, creatorcash.OutcomeCounted},
	} {
		if got := creatorcash.Decide(c.paused, c.banned, c.eligible, c.window); got != c.want {
			t.Errorf("%+v: %s", c, got)
		}
	}
}

// memTx is an in-memory event transaction that records the order of calls.
type memTx struct {
	posts    map[string]creatorcash.Post
	counts   map[string]int64 // post|day|revision
	days     map[string]creatorcash.Day
	closed   map[time.Time]bool
	banned   map[string]bool
	eligible map[string]creatorcash.Eligibility
	calls    []string
}

func newMem() *memTx {
	return &memTx{posts: map[string]creatorcash.Post{}, counts: map[string]int64{}, days: map[string]creatorcash.Day{},
		closed: map[time.Time]bool{}, banned: map[string]bool{}, eligible: map[string]creatorcash.Eligibility{}}
}

func key(post string, d time.Time) string { return post + "|" + d.Format(time.DateOnly) }

func (m *memTx) LockMonthShared(_ context.Context, month time.Time) error {
	m.calls = append(m.calls, "month:"+month.Format("2006-01"))
	return nil
}

func (m *memTx) LockCreator(_ context.Context, u string) (bool, error) {
	m.calls = append(m.calls, "creator:"+u)
	return true, nil
}

func (m *memTx) Post(_ context.Context, id string) (creatorcash.Post, bool, error) {
	p, ok := m.posts[id]
	return p, ok, nil
}

func (m *memTx) Count(_ context.Context, id string, d time.Time, rev int64) (int64, bool, error) {
	q, ok := m.counts[fmt.Sprintf("%s|%d", key(id, d), rev)]
	return q, ok, nil
}

func (m *memTx) MonthClosed(_ context.Context, month time.Time) (bool, error) {
	return m.closed[month], nil
}

func (m *memTx) DayDecided(_ context.Context, id string, d time.Time) (bool, error) {
	_, ok := m.days[key(id, d)]
	return ok, nil
}

func (m *memTx) MaxRevision(_ context.Context, id string, d time.Time) (int64, error) {
	var top int64
	for k := range m.counts {
		var rev int64
		if strings.HasPrefix(k, key(id, d)+"|") {
			_, _ = fmt.Sscanf(k[len(key(id, d))+1:], "%d", &rev)
			top = max(top, rev)
		}
	}
	return top, nil
}

func (m *memTx) EligibleOn(_ context.Context, u string, d time.Time) (creatorcash.Eligibility, error) {
	m.calls = append(m.calls, "eligible:"+d.Format(time.DateOnly))
	e, ok := m.eligible[u]
	if !ok {
		return creatorcash.Eligibility{Basis: "none"}, nil
	}
	return e, nil
}

func (m *memTx) UserBanned(_ context.Context, u string) (bool, error) { return m.banned[u], nil }

func (m *memTx) InsertPost(_ context.Context, p creatorcash.Post, _ string, _ time.Time) error {
	m.posts[p.PostID] = p
	return nil
}

func (m *memTx) InsertCount(_ context.Context, id string, d time.Time, rev, q int64, _ string, _ time.Time) error {
	m.counts[fmt.Sprintf("%s|%d", key(id, d), rev)] = q
	return nil
}

func (m *memTx) InsertDay(_ context.Context, d creatorcash.Day) error {
	m.days[key(d.PostID, d.EarnDay)] = d
	return nil
}

func apply(t *testing.T, s *creatorcash.Views, tx *memTx, paused bool, mod func(map[string]any)) creatorcash.Result {
	t.Helper()
	r, err := s.Apply(context.Background(), tx, "ev", received, paused, body(mod))
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	return r
}

// TestApplyRuleOrder: already_processed, then month_closed, then a decided day (revised or
// stale_revision), then the decision; the month lock comes before the creators row, and
// eligibility is read once, for the Lao posting day.
func TestApplyRuleOrder(t *testing.T) {
	s := creatorcash.NewViews(rates(t))
	tx := newMem()
	tx.eligible["u_42"] = creatorcash.Eligibility{Eligible: true, Basis: "target", Version: 3}

	r := apply(t, s, tx, false, nil)
	if r.Outcome != creatorcash.OutcomeCounted || r.AmountLAK != 2060 {
		t.Fatalf("first count: %+v", r)
	}
	if got := strings.Join(tx.calls, ","); got != "month:2027-01,creator:u_42,eligible:2026-12-28" {
		t.Errorf("calls %s", got)
	}
	if d := tx.days[key("p_123", day("2027-01-05"))]; d.Rate.String() != "5.0000" || d.AmountLAK != 2060 || d.Outcome != creatorcash.OutcomeCounted {
		t.Errorf("day %+v", d)
	}
	// The same revision and count again: already_processed, even once the month is closed.
	tx.closed[day("2027-01-01")] = true
	if r := apply(t, s, tx, false, nil); r.Outcome != creatorcash.OutcomeAlreadyProcessed || r.AmountLAK != 0 {
		t.Errorf("replay: %+v", r)
	}
	// A new revision of a closed month: month_closed, nothing stored.
	if r := apply(t, s, tx, false, func(m map[string]any) { m["revision"] = 2 }); r.Outcome != creatorcash.OutcomeMonthClosed {
		t.Errorf("closed: %+v", r)
	}
	if _, ok := tx.counts[key("p_123", day("2027-01-05"))+"|2"]; ok {
		t.Error("month_closed stored a revision")
	}
	tx.closed = map[time.Time]bool{}
	// Revision 3 then 2: revised, then stale_revision; no new money either way.
	if r := apply(t, s, tx, false, func(m map[string]any) { m["revision"], m["quantity"] = 3, 500 }); r.Outcome != creatorcash.OutcomeRevised || r.AmountLAK != 0 {
		t.Errorf("revision 3: %+v", r)
	}
	if r := apply(t, s, tx, false, func(m map[string]any) { m["revision"], m["quantity"] = 2, 450 }); r.Outcome != creatorcash.OutcomeStaleRevision {
		t.Errorf("revision 2: %+v", r)
	}
	// A later day reuses the stored eligibility (no second read).
	tx.calls = nil
	tx.eligible["u_42"] = creatorcash.Eligibility{Basis: "none"}
	if r := apply(t, s, tx, false, func(m map[string]any) { m["earn_day"] = "2027-01-04" }); r.Outcome != creatorcash.OutcomeCounted {
		t.Errorf("later day: %+v", r)
	}
	for _, c := range tx.calls {
		if strings.HasPrefix(c, "eligible:") {
			t.Errorf("eligibility read again: %v", tx.calls)
		}
	}
}

func TestApplyOutcomes(t *testing.T) {
	s := creatorcash.NewViews(rates(t))
	elig := creatorcash.Eligibility{Eligible: true, Basis: "founding", Version: 1}
	for _, c := range []struct {
		name    string
		paused  bool
		banned  bool
		elig    *creatorcash.Eligibility
		mod     func(map[string]any)
		outcome string
		amount  int64
	}{
		{"paused beats ban", true, true, &elig, nil, creatorcash.OutcomePaused, 0},
		{"banned", false, true, &elig, nil, creatorcash.OutcomeUserBanned, 0},
		{"not eligible", false, false, nil, nil, creatorcash.OutcomeNotEligible, 0},
		{"day 61", false, false, &elig, func(m map[string]any) { m["posted_at"] = "2026-11-06T10:00:00Z" }, creatorcash.OutcomeOutsideWindow, 0},
		{"day 60", false, false, &elig, func(m map[string]any) { m["posted_at"] = "2026-11-07T10:00:00Z" }, creatorcash.OutcomeCounted, 2060},
		{"quantity 0", false, false, &elig, func(m map[string]any) { m["quantity"] = 0 }, creatorcash.OutcomeCounted, 0},
		{"photo", false, false, &elig, func(m map[string]any) { m["metric"], m["quantity"] = creatorcash.MetricPhoto, 7 }, creatorcash.OutcomeCounted, 8},
	} {
		tx := newMem()
		tx.banned["u_42"] = c.banned
		if c.elig != nil {
			tx.eligible["u_42"] = *c.elig
		}
		r := apply(t, s, tx, c.paused, c.mod)
		if r.Outcome != c.outcome || r.AmountLAK != c.amount {
			t.Errorf("%s: %+v", c.name, r)
		}
		// A refused day stays refused for every later revision.
		if r := apply(t, s, tx, false, func(m map[string]any) {
			if c.mod != nil {
				c.mod(m)
			}
			m["revision"] = 2
		}); r.Outcome != creatorcash.OutcomeRevised || r.AmountLAK != 0 {
			t.Errorf("%s revision 2: %+v", c.name, r)
		}
	}
}

func TestApplyRejects(t *testing.T) {
	s := creatorcash.NewViews(rates(t))
	tx := newMem()
	apply(t, s, tx, false, nil)
	for name, mod := range map[string]func(map[string]any){
		"other user":                    func(m map[string]any) { m["user_id"] = "u_7" },
		"other metric":                  func(m map[string]any) { m["metric"] = creatorcash.MetricPhoto },
		"other posted_at":               func(m map[string]any) { m["posted_at"] = "2026-12-28T04:11:00Z" },
		"same revision, other quantity": func(m map[string]any) { m["quantity"] = 413 },
	} {
		if _, err := s.Apply(context.Background(), tx, "ev2", received, false, body(mod)); !isInvalid(err) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func cr(user string, estimate int64, days ...creatorcash.DayCount) creatorcash.Creator {
	return creatorcash.Creator{UserID: user, Estimate: estimate, Days: days}
}

// TestComputeClose: cap first, then the budget factor, then the hold; every step rounds down and
// F never sums above B.
func TestComputeClose(t *testing.T) {
	r := rates(t)
	reel := func(q int64) creatorcash.DayCount { return creatorcash.DayCount{Quantity: q, Rate: r.Reel} }
	photo := func(q int64) creatorcash.DayCount { return creatorcash.DayCount{Quantity: q, Rate: r.Photo} }

	t.Run("within budget", func(t *testing.T) {
		run, lines := creatorcash.Compute([]creatorcash.Creator{cr("a", 2060, reel(412)), cr("b", 9, photo(3), photo(4))}, 1_000_000, r)
		if run.FactorNum != 1 || run.FactorDen != 1 || run.Final != 2060+3+5 || run.Held != 0 {
			t.Fatalf("run %+v", run)
		}
		if l := lines[1]; l.Full != 8 || l.Final != 8 || l.MonthClose() != -1 {
			t.Errorf("b %+v (each day rounds down: 3 + 5)", l)
		}
	})
	t.Run("cap", func(t *testing.T) {
		_, lines := creatorcash.Compute([]creatorcash.Creator{cr("a", 2_500_000, reel(500_000))}, 10_000_000, r)
		if l := lines[0]; l.Full != 2_500_000 || l.Capped != 2_000_000 || l.Final != 2_000_000 || l.OverCap() != 500_000 || l.MonthClose() != -500_000 {
			t.Errorf("%+v", l)
		}
	})
	t.Run("budget cut above the floor", func(t *testing.T) {
		// E = 1,000,000 + 600,000 = 1,600,000 > B = 1,200,000: factor 3/4 (above 3/5).
		run, lines := creatorcash.Compute([]creatorcash.Creator{cr("a", 0, reel(200_000)), cr("b", 0, reel(120_000))}, 1_200_000, r)
		if run.FactorNum != 3 || run.FactorDen != 4 || lines[0].Cut != 750_000 || lines[1].Cut != 450_000 || run.Held != 0 || run.Final != 1_200_000 {
			t.Errorf("run %+v lines %+v", run, lines)
		}
	})
	t.Run("floor and hold", func(t *testing.T) {
		// E = 3,000,000 (a capped at 2,000,000) > B = 1,000,000; B/E = 1/3 < 3/5, so the factor is
		// the floor: P = 1,200,000 + 600,000 = 1,800,000 > B, held in proportion.
		run, lines := creatorcash.Compute([]creatorcash.Creator{cr("a", 2_500_000, reel(500_000)), cr("b", 1_000_000, reel(200_000))}, 1_000_000, r)
		if run.FactorNum != 3 || run.FactorDen != 5 {
			t.Fatalf("factor %d/%d", run.FactorNum, run.FactorDen)
		}
		a, b := lines[0], lines[1]
		if a.Cut != 1_200_000 || b.Cut != 600_000 {
			t.Errorf("cut a %d b %d", a.Cut, b.Cut)
		}
		// H = P − floor(P × B ÷ ΣP): a 1,200,000 − 666,666, b 600,000 − 333,333.
		if a.Held != 533_334 || b.Held != 266_667 || a.Final != 666_666 || b.Final != 333_333 {
			t.Errorf("a %+v b %+v", a, b)
		}
		if run.Final > run.Budget || run.Final != a.Final+b.Final || run.Held != a.Held+b.Held || run.Cut != run.Final+run.Held {
			t.Errorf("run %+v", run)
		}
		if a.MonthClose() != 666_666-2_500_000 {
			t.Errorf("month_close %d", a.MonthClose())
		}
	})
	t.Run("nobody", func(t *testing.T) {
		run, lines := creatorcash.Compute(nil, 1, r)
		if len(lines) != 0 || run.Final != 0 || run.FactorNum != 1 {
			t.Errorf("%+v", run)
		}
	})
}

func TestCloseAt(t *testing.T) {
	// 02:00 Lao on 15 Feb is 19:00 UTC on 14 Feb; December's close is in January of the next year.
	if got := creatorcash.CloseAt(day("2027-01-01")); !got.Equal(time.Date(2027, 2, 14, 19, 0, 0, 0, time.UTC)) {
		t.Errorf("January: %v", got)
	}
	if got := creatorcash.CloseAt(day("2026-12-01")); !got.Equal(time.Date(2027, 1, 14, 19, 0, 0, 0, time.UTC)) {
		t.Errorf("December: %v", got)
	}
}

type memClose struct {
	closed  bool
	writes  int
	creator []creatorcash.Creator
	calls   []string
}

func (m *memClose) InTx(_ context.Context, fn func(creatorcash.CloseTx) error) error { return fn(m) }

func (m *memClose) LockMonthExclusive(context.Context, time.Time) error {
	m.calls = append(m.calls, "month")
	return nil
}

func (m *memClose) MonthClosed(context.Context, time.Time) (bool, error) { return m.closed, nil }

func (m *memClose) Creators(context.Context, time.Time) ([]creatorcash.Creator, error) {
	return m.creator, nil
}

func (m *memClose) LockCreator(_ context.Context, u string) (bool, error) {
	m.calls = append(m.calls, u)
	return true, nil
}

func (m *memClose) WriteLine(context.Context, time.Time, creatorcash.Line, time.Time) error {
	m.writes++
	return nil
}

func (m *memClose) WriteRun(context.Context, creatorcash.Run) error {
	m.writes++
	m.closed = true
	return nil
}

func TestCloserRefusesAndIsIdempotent(t *testing.T) {
	r := rates(t)
	jan := day("2027-01-01")
	st := &memClose{creator: []creatorcash.Creator{cr("a", 0, creatorcash.DayCount{Quantity: 10, Rate: r.Reel}), cr("b", 0)}}
	early := creatorcash.NewCloser(st, r, 1000, func() time.Time { return time.Date(2027, 2, 14, 18, 59, 59, 0, time.UTC) })
	if _, err := early.Close(context.Background(), jan); !errors.Is(err, creatorcash.ErrTooEarly) || st.writes != 0 {
		t.Fatalf("early: %v, %d writes", err, st.writes)
	}
	c := creatorcash.NewCloser(st, r, 1000, func() time.Time { return time.Date(2027, 2, 14, 19, 0, 0, 0, time.UTC) })
	res, err := c.Close(context.Background(), jan)
	if err != nil || res.AlreadyClosed || st.writes != 3 || len(res.Lines) != 2 || res.Run.Month != jan {
		t.Fatalf("close: %+v %v, %d writes", res, err, st.writes)
	}
	if strings.Join(st.calls, ",") != "month,a,b" {
		t.Errorf("lock order %v", st.calls)
	}
	res, err = c.Close(context.Background(), jan)
	if err != nil || !res.AlreadyClosed || st.writes != 3 {
		t.Errorf("re-run: %+v %v, %d writes", res, err, st.writes)
	}
}

package earn_test

import (
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
)

func TestDecidePost(t *testing.T) {
	written := time.Date(2026, 11, 25, 4, 0, 0, 0, time.UTC) // delivered late: the lock runs from the write
	ok := earn.PostCreated{PostID: "p1", UserID: "u1", PlaceTagged: true, NewMediaCount: 1, CaptionLength: 10, PhoneVerified: true}
	with := func(f func(*earn.PostCreated)) earn.PostCreated { p := ok; f(&p); return p }

	tests := []struct {
		name      string
		post      earn.PostCreated
		day       earn.DayState
		outcome   string
		amount    int
		qualified bool
	}{
		{"phone unverified", with(func(p *earn.PostCreated) { p.PhoneVerified = false }), earn.DayState{}, earn.OutcomePhoneUnverified, 0, false},
		{"no place tag", with(func(p *earn.PostCreated) { p.PlaceTagged = false }), earn.DayState{}, earn.OutcomeNoPlaceTag, 0, false},
		{"no new media", with(func(p *earn.PostCreated) { p.NewMediaCount = 0 }), earn.DayState{}, earn.OutcomeNoNewMedia, 0, false},
		{"caption 9 chars", with(func(p *earn.PostCreated) { p.CaptionLength = 9 }), earn.DayState{}, earn.OutcomeCaptionTooShort, 0, false},
		{"caption exactly 10 chars, 1st post", ok, earn.DayState{}, earn.OutcomeAwarded, 10, true},
		{"3rd post", ok, earn.DayState{QualifiedPostsBefore: 2}, earn.OutcomeAwarded, 10, true},
		{"4th post", ok, earn.DayState{QualifiedPostsBefore: 3}, earn.OutcomeAwarded, 5, true},
		{"5th post", ok, earn.DayState{QualifiedPostsBefore: 4}, earn.OutcomeAwarded, 5, true},
		{"6th post", ok, earn.DayState{QualifiedPostsBefore: 5}, earn.OutcomeDailyPostLimit, 0, true},
		{"cap clamps 10 to 5", ok, earn.DayState{EarnedCounting: 145}, earn.OutcomeAwarded, 5, true},
		{"cap clamps 5 to 2", ok, earn.DayState{QualifiedPostsBefore: 3, EarnedCounting: 148}, earn.OutcomeAwarded, 2, true},
		{"cap reached", ok, earn.DayState{EarnedCounting: 150}, earn.OutcomeDailyCapReached, 0, true},
		{"over cap (admin seeded) earns 0", ok, earn.DayState{EarnedCounting: 170}, earn.OutcomeDailyCapReached, 0, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := earn.Default.DecidePost(tc.post, written, tc.day)
			if d.Outcome != tc.outcome || d.Amount != tc.amount || d.Qualified != tc.qualified {
				t.Fatalf("got outcome=%s amount=%d qualified=%v, want %s %d %v",
					d.Outcome, d.Amount, d.Qualified, tc.outcome, tc.amount, tc.qualified)
			}
			if want := written.Add(7 * 24 * time.Hour); !d.SpendableAfter.Equal(want) {
				t.Errorf("spendable_after = %s, want %s", d.SpendableAfter, want)
			}
		})
	}
}

func TestPostRuleKey(t *testing.T) {
	if got := earn.PostRuleKey("p1", "u1"); got != "post:p1:earn:u1:1" {
		t.Errorf("rule_key = %q", got)
	}
	// Spec B.1 format {source_type}:{source_id}:{type}:{user_id}:{seq}.
	if got := earn.PostTakeBackRuleKey("p1", "u1"); got != "post:p1:take_back:u1:1" {
		t.Errorf("take-back rule_key = %q", got)
	}
}

func TestLaoDayBoundary(t *testing.T) {
	tests := []struct {
		at   string
		want string
	}{
		{"2026-11-22T16:59:59Z", "2026-11-22"},
		{"2026-11-22T17:00:00Z", "2026-11-23"},
	}
	for _, tc := range tests {
		t.Run(tc.at, func(t *testing.T) {
			at, err := time.Parse(time.RFC3339, tc.at)
			if err != nil {
				t.Fatal(err)
			}
			if got := earn.LaoDay(at).Format(time.DateOnly); got != tc.want {
				t.Errorf("LaoDay(%s) = %s, want %s", tc.at, got, tc.want)
			}
			// LaoMidnight is the same day's first instant, not a UTC date.
			mid := earn.LaoMidnight(at)
			if got := mid.In(earn.Lao).Format(time.DateTime); got != tc.want+" 00:00:00" {
				t.Errorf("LaoMidnight(%s) = %s, want %s 00:00:00", tc.at, got, tc.want)
			}
		})
	}
}

func TestLaoMonthBounds(t *testing.T) {
	nov := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	t0, t1 := earn.LaoMonthBounds(nov)
	if !t0.Equal(time.Date(2026, 10, 31, 17, 0, 0, 0, time.UTC)) || !t1.Equal(time.Date(2026, 11, 30, 17, 0, 0, 0, time.UTC)) {
		t.Errorf("bounds = %s .. %s", t0, t1)
	}
	// 1 Dec 02:00 in Vientiane is still 30 Nov in UTC: the previous Lao month is November.
	if got := earn.PreviousLaoMonth(time.Date(2026, 11, 30, 19, 0, 0, 0, time.UTC)); !got.Equal(nov) {
		t.Errorf("previous month = %v", got)
	}
	if got := earn.PreviousLaoMonth(time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC)); !got.Equal(time.Date(2025, 12, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("previous of January = %s", got)
	}
}

// The keys the ledger pauses post earning with are derived here; the kill switch grammar and the
// operators' runbooks spell them out.
func TestPauseSwitchKeys(t *testing.T) {
	if got := earn.RuleSwitchKey(earn.RulePost); got != "earn.rule.post" {
		t.Errorf("post rule key = %q", got)
	}
	if got := earn.CategorySwitchKey(earn.CategoryCreate); got != "earn.category.create" {
		t.Errorf("create category key = %q", got)
	}
}

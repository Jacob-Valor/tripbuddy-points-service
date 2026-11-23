package earn_test

import (
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
)

func TestDecidePost(t *testing.T) {
	at := time.Date(2026, 11, 23, 3, 0, 0, 0, time.UTC) // 10:00 in Vientiane
	written := at.Add(49 * time.Hour)                   // delivered late: the lock runs from the write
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
			d := earn.Default.DecidePost(tc.post, at, written, tc.day)
			if d.Outcome != tc.outcome || d.Amount != tc.amount || d.Qualified != tc.qualified {
				t.Fatalf("got outcome=%s amount=%d qualified=%v, want %s %d %v",
					d.Outcome, d.Amount, d.Qualified, tc.outcome, tc.amount, tc.qualified)
			}
			if d.RuleKey != "post:p1:earn:u1:1" {
				t.Errorf("rule_key = %q", d.RuleKey)
			}
			if d.ActionDay.Format(time.DateOnly) != "2026-11-23" {
				t.Errorf("action_day = %s, want the occurred day", d.ActionDay)
			}
			if want := written.Add(7 * 24 * time.Hour); !d.SpendableAfter.Equal(want) {
				t.Errorf("spendable_after = %s, want %s", d.SpendableAfter, want)
			}
		})
	}
}

func TestLaoDayBoundary(t *testing.T) {
	tests := []struct {
		at   string
		want string
	}{
		{"2026-11-22T16:59:59Z", "2026-11-22"},
		{"2026-11-22T17:00:00Z", "2026-11-23"},
		{"2026-11-22T23:30:00Z", "2026-11-23"},
		{"2026-11-23T00:00:00+07:00", "2026-11-23"},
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
			if got := earn.Default.DecidePost(earn.PostCreated{}, at, at.Add(time.Hour), earn.DayState{}).ActionDay.Format(time.DateOnly); got != tc.want {
				t.Errorf("DecidePost action_day = %s, want %s", got, tc.want)
			}
		})
	}
}

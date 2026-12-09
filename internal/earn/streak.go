package earn

import (
	"fmt"
	"time"
)

// RuleStreak is the earn rule of app.opened (intent 0051); its kill switch is
// RuleSwitchKey(RuleStreak), next to CategorySwitchKey(CategoryDaily).
const RuleStreak = "streak"

// Streak outcomes, next to the shared ones (awarded, daily_cap_reached, already_processed, paused,
// user_banned, not_eligible, phone_unverified).
const (
	// OutcomeNotCounted: the session was in the foreground for less than CountedOpen (Spec §1.1).
	OutcomeNotCounted = "not_counted"
	// OutcomeStaleDay: the open's Lao day is before a day already decided for the user (a late
	// delivery); streak days are decided in day order, so it changes nothing.
	OutcomeStaleDay = "stale_day"
	// OutcomeSaved is the stored outcome of a missed day a freeze saved (streak_days only).
	OutcomeSaved = "saved"
)

// Streak day kinds (streak_days.kind) and freezes (streak_days.freeze).
const (
	StreakCounted = "counted"
	StreakSaved   = "saved"
	StreakRefused = "refused"

	FreezeFree   = "free"
	FreezeBought = "bought"
)

var (
	StreakKinds    = []string{StreakCounted, StreakSaved, StreakRefused}
	Freezes        = []string{FreezeFree, FreezeBought}
	StreakOutcomes = []string{OutcomeAwarded, OutcomeDailyCapReached, OutcomePaused, OutcomeUserBanned, OutcomeNotEligible,
		OutcomeDeletionPending, OutcomeUnderAge, OutcomeAgeUnknown, OutcomeTestGroup, OutcomeSaved}
)

// StreakSettings are Appendix A "Earn · Daily".
type StreakSettings struct {
	DayPoints   int           // [5] for the first counted open of a Lao day
	Day7Bonus   int           // [20] when the run reaches a multiple of CycleDays
	CycleDays   int           // [7]
	CountedOpen time.Duration // [3 s] in the foreground
	// MaxBoughtFreezes is how many bought freezes a user may hold, besides the one free freeze per
	// ISO week ([2]; buying is Phase 1b).
	MaxBoughtFreezes int
}

// AppOpened is the data of an app.opened event: one app session the backend received.
type AppOpened struct {
	UserID            string `json:"user_id"`
	ForegroundSeconds *int   `json:"foreground_seconds"`
	PhoneVerified     *bool  `json:"phone_verified"`
	PhoneID           string `json:"phone_id,omitempty"`
	DeviceID          string `json:"device_id,omitempty"`
}

// Counted reports whether the session is a counted open (Spec §1.1).
func (s StreakSettings) Counted(o AppOpened) bool {
	return o.ForegroundSeconds != nil && time.Duration(*o.ForegroundSeconds)*time.Second >= s.CountedOpen
}

// StreakState is a user's streak as their latest streak day (counted or saved) left it.
type StreakState struct {
	LastDay        time.Time // Lao date (UTC midnight); zero: no streak day yet
	Days           int       // run length on LastDay
	LastFreeFreeze time.Time // Lao date of the last day a free freeze saved; zero: never
	BoughtFreezes  int       // held after LastDay
	// FirstRefused is the earliest refused day (banned or not eligible) after LastDay; zero: none.
	// That day already has its row, so no freeze can save it: the run breaks there.
	FirstRefused time.Time
}

// SavedDay is a missed day a freeze saved: a streak day with no points.
type SavedDay struct {
	Day    time.Time
	Days   int // run length on that day
	Freeze string
}

// StreakStep is what a counted open on a day does to the streak: the missed days it saves first,
// then the day itself.
type StreakStep struct {
	Saved         []SavedDay
	Broken        bool // a missed day no freeze could save: the run restarts at Day 1
	Days          int  // run length on the day
	CycleDay      int  // 1..CycleDays
	Day7          bool // the day completes a cycle: Day 7 bonus and the wheel's extra spin
	BoughtFreezes int  // held after the day
}

// WeekStart is the Monday of day's ISO week (day is a Lao date as UTC midnight).
func WeekStart(day time.Time) time.Time {
	return day.AddDate(0, 0, -((int(day.Weekday()) + 6) % 7))
}

// saveThrough walks the missed days after st.LastDay up to and including through: each takes the
// free freeze of its ISO week when that week's is unused, else a bought one. The first day neither
// saves breaks the run; then no freeze is used (nothing would be saved). A refused day is a missed
// day no freeze can save (it is decided already), so a refused day in the walk breaks the run.
func (s StreakSettings) saveThrough(st StreakState, through time.Time) (saved []SavedDay, after StreakState, broken bool) {
	if !st.FirstRefused.IsZero() && st.FirstRefused.After(st.LastDay) && !st.FirstRefused.After(through) {
		return nil, StreakState{LastFreeFreeze: st.LastFreeFreeze, BoughtFreezes: st.BoughtFreezes}, true
	}
	after = st
	for m := st.LastDay.AddDate(0, 0, 1); !m.After(through); m = m.AddDate(0, 0, 1) {
		freeze := ""
		switch {
		case after.LastFreeFreeze.IsZero() || !WeekStart(after.LastFreeFreeze).Equal(WeekStart(m)):
			freeze, after.LastFreeFreeze = FreezeFree, m
		case after.BoughtFreezes > 0:
			freeze = FreezeBought
			after.BoughtFreezes--
		default:
			return nil, StreakState{LastFreeFreeze: st.LastFreeFreeze, BoughtFreezes: st.BoughtFreezes}, true
		}
		after.Days++
		after.LastDay = m
		saved = append(saved, SavedDay{Day: m, Days: after.Days, Freeze: freeze})
	}
	return saved, after, false
}

// Advance is the streak step of a counted open on day, which must be after st.LastDay (Spec §1.1):
// the next day continues the run; missed days are saved by freezes (1 free per ISO week, used on
// the first missed day, then bought ones), or the run restarts at Day 1.
func (s StreakSettings) Advance(st StreakState, day time.Time) StreakStep {
	if st.LastDay.IsZero() {
		return StreakStep{Days: 1, CycleDay: 1, BoughtFreezes: st.BoughtFreezes}
	}
	saved, after, broken := s.saveThrough(st, day.AddDate(0, 0, -1))
	n := after.Days + 1
	if broken {
		n = 1
	}
	return StreakStep{
		Saved: saved, Broken: broken, Days: n, CycleDay: (n-1)%s.CycleDays + 1,
		Day7: n%s.CycleDays == 0, BoughtFreezes: after.BoughtFreezes,
	}
}

// StreakStatus is the streak as the app shows it on today (Lao date), before or after today's open.
type StreakStatus struct {
	Days                int  // the live run: 0 when there is none or it already broke
	CycleDay            int  // 1..CycleDays; 0 with no run
	CountedToday        bool // today's open already counted
	FreeFreezeAvailable bool // this ISO week's free freeze is still unused (after the saves pending)
	BoughtFreezes       int
	NextOpenIsDay7      bool // today's open, not yet made, would complete a cycle
	ReminderDue         bool // 8 PM push: a run of 2+ days and no counted open today (Spec §1.1)
}

// Status projects st onto today: missed days up to yesterday are saved as the next open would save
// them (nothing is written until it comes).
func (s StreakSettings) Status(st StreakState, today time.Time) StreakStatus {
	out := StreakStatus{BoughtFreezes: st.BoughtFreezes}
	after := st
	switch {
	case st.LastDay.IsZero():
	case st.LastDay.Equal(today):
		out.CountedToday = true
	default:
		var broken bool
		_, after, broken = s.saveThrough(st, today.AddDate(0, 0, -1))
		if broken {
			after.Days = 0
		}
	}
	out.Days, out.BoughtFreezes = after.Days, after.BoughtFreezes
	if out.Days > 0 {
		out.CycleDay = (out.Days-1)%s.CycleDays + 1
	}
	out.FreeFreezeAvailable = after.LastFreeFreeze.IsZero() || !WeekStart(after.LastFreeFreeze).Equal(WeekStart(today))
	out.NextOpenIsDay7 = !out.CountedToday && (out.Days+1)%s.CycleDays == 0
	out.ReminderDue = !out.CountedToday && out.Days >= 2
	return out
}

// StreakLookbackDays bounds how far back a live run's last day can be: CycleDays missed days span
// at most two ISO weeks (two free freezes) plus MaxBoughtFreezes, far fewer than this.
func (s StreakSettings) StreakLookbackDays() int { return s.CycleDays + s.MaxBoughtFreezes + 1 }

// StreakPoints is what a counted day pays under the daily cap, given the points already earned that
// Lao day in counting categories: DayPoints first, then the Day 7 bonus from what room is left.
func (s Settings) StreakPoints(step StreakStep, earnedCounting int) (day, bonus int) {
	room := max(s.DailyCap-earnedCounting, 0)
	day = min(s.Streak.DayPoints, room)
	if step.Day7 {
		bonus = min(s.Streak.Day7Bonus, room-day)
	}
	return day, bonus
}

// StreakRuleKey is the B.1 rule_key of a streak earn: seq 1 the day's points, seq 2 the Day 7
// bonus (Spec B.1 example streak:2026-12-01:earn:42:1).
func StreakRuleKey(day time.Time, userID string, seq int) string {
	return fmt.Sprintf("streak:%s:earn:%s:%d", day.Format(time.DateOnly), userID, seq)
}

package earn_test

import (
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
)

// Lao dates: 2026-11-23 is a Monday; the ISO week runs to Sunday 2026-11-29.
func d(day int) time.Time { return time.Date(2026, 11, day, 0, 0, 0, 0, time.UTC) }

func TestStreakAdvance(t *testing.T) {
	st := earn.Default.Streak
	tests := []struct {
		name     string
		state    earn.StreakState
		day      time.Time
		days     int
		cycle    int
		day7     bool
		broken   bool
		saved    []string // freeze of each saved day
		boughtAf int
	}{
		{"first open ever is Day 1", earn.StreakState{}, d(25), 1, 1, false, false, nil, 0},
		{"next day continues", earn.StreakState{LastDay: d(24), Days: 3}, d(25), 4, 4, false, false, nil, 0},
		{"Day 7 completes a cycle", earn.StreakState{LastDay: d(24), Days: 6}, d(25), 7, 7, true, false, nil, 0},
		{"Day 8 starts a new cycle", earn.StreakState{LastDay: d(24), Days: 7}, d(25), 8, 1, false, false, nil, 0},
		{"Day 14 is a Day 7 again", earn.StreakState{LastDay: d(24), Days: 13}, d(25), 14, 7, true, false, nil, 0},
		{"one missed day: the free freeze saves it", earn.StreakState{LastDay: d(23), Days: 3}, d(25), 5, 5, false, false, []string{earn.FreezeFree}, 0},
		{"a saved day counts toward Day 7", earn.StreakState{LastDay: d(23), Days: 5}, d(25), 7, 7, true, false, []string{earn.FreezeFree}, 0},
		{"a saved 7th day pays no bonus: the open is cycle day 1",
			earn.StreakState{LastDay: d(23), Days: 6}, d(25), 8, 1, false, false, []string{earn.FreezeFree}, 0},
		{"free freeze already used this week, none bought: Day 1",
			earn.StreakState{LastDay: d(25), Days: 4, LastFreeFreeze: d(24)}, d(27), 1, 1, false, true, nil, 0},
		{"free freeze used last week is available again",
			earn.StreakState{LastDay: d(23), Days: 4, LastFreeFreeze: d(22)}, d(25), 6, 6, false, false, []string{earn.FreezeFree}, 0},
		{"two missed days in one week, no bought freeze: Day 1", earn.StreakState{LastDay: d(23), Days: 3}, d(26), 1, 1, false, true, nil, 0},
		{"two missed days in one week, one bought freeze after the free one",
			earn.StreakState{LastDay: d(23), Days: 3, BoughtFreezes: 2}, d(26), 6, 6, false, false, []string{earn.FreezeFree, earn.FreezeBought}, 1},
		{"missed Sunday and Monday: each week's free freeze",
			earn.StreakState{LastDay: d(28), Days: 2, LastFreeFreeze: d(17)}, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), 5, 5, false, false,
			[]string{earn.FreezeFree, earn.FreezeFree}, 0},
		{"a refused day no freeze can save breaks the run: Mon counted, Tue refused, Wed",
			earn.StreakState{LastDay: d(23), Days: 3, FirstRefused: d(24)}, d(25), 1, 1, false, true, nil, 0},
		{"a refused day after a missed one still breaks the run, no freeze used",
			earn.StreakState{LastDay: d(23), Days: 3, BoughtFreezes: 2, FirstRefused: d(25)}, d(26), 1, 1, false, true, nil, 2},
		{"broken run uses no freeze", earn.StreakState{LastDay: d(23), Days: 3, BoughtFreezes: 1}, d(27), 1, 1, false, true, nil, 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := st.Advance(tc.state, tc.day)
			if got.Days != tc.days || got.CycleDay != tc.cycle || got.Day7 != tc.day7 || got.Broken != tc.broken || got.BoughtFreezes != tc.boughtAf {
				t.Errorf("Advance = %+v", got)
			}
			if len(got.Saved) != len(tc.saved) {
				t.Fatalf("saved = %+v, want %v", got.Saved, tc.saved)
			}
			for i, s := range got.Saved {
				if s.Freeze != tc.saved[i] || !s.Day.Equal(tc.state.LastDay.AddDate(0, 0, i+1)) || s.Days != tc.state.Days+i+1 {
					t.Errorf("saved[%d] = %+v", i, s)
				}
			}
		})
	}
}

func TestStreakStatus(t *testing.T) {
	st := earn.Default.Streak
	tests := []struct {
		name  string
		state earn.StreakState
		today time.Time
		want  earn.StreakStatus
	}{
		{"no streak yet", earn.StreakState{}, d(25), earn.StreakStatus{FreeFreezeAvailable: true}},
		{"counted today", earn.StreakState{LastDay: d(25), Days: 3}, d(25),
			earn.StreakStatus{Days: 3, CycleDay: 3, CountedToday: true, FreeFreezeAvailable: true}},
		{"opened yesterday, run of 2: reminder due", earn.StreakState{LastDay: d(24), Days: 2}, d(25),
			earn.StreakStatus{Days: 2, CycleDay: 2, FreeFreezeAvailable: true, ReminderDue: true}},
		{"run of 1: no reminder", earn.StreakState{LastDay: d(24), Days: 1}, d(25),
			earn.StreakStatus{Days: 1, CycleDay: 1, FreeFreezeAvailable: true}},
		{"next open is Day 7", earn.StreakState{LastDay: d(24), Days: 6}, d(25),
			earn.StreakStatus{Days: 6, CycleDay: 6, FreeFreezeAvailable: true, NextOpenIsDay7: true, ReminderDue: true}},
		{"missed yesterday: the free freeze will save it, none left this week", earn.StreakState{LastDay: d(23), Days: 3}, d(25),
			earn.StreakStatus{Days: 4, CycleDay: 4, ReminderDue: true}},
		{"missed two days: broken", earn.StreakState{LastDay: d(23), Days: 3}, d(26),
			earn.StreakStatus{FreeFreezeAvailable: true}},
		{"free freeze used this week", earn.StreakState{LastDay: d(25), Days: 4, LastFreeFreeze: d(24)}, d(25),
			earn.StreakStatus{Days: 4, CycleDay: 4, CountedToday: true}},
		{"bought freezes shown", earn.StreakState{LastDay: d(25), Days: 1, BoughtFreezes: 2}, d(25),
			earn.StreakStatus{Days: 1, CycleDay: 1, CountedToday: true, FreeFreezeAvailable: true, BoughtFreezes: 2}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := st.Status(tc.state, tc.today); got != tc.want {
				t.Errorf("Status = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestStreakPoints(t *testing.T) {
	plain, day7 := earn.StreakStep{Days: 3}, earn.StreakStep{Days: 7, Day7: true}
	tests := []struct {
		name       string
		step       earn.StreakStep
		earned     int
		day, bonus int
	}{
		{"plain day +5", plain, 0, 5, 0},
		{"Day 7 +5 +20", day7, 0, 5, 20},
		{"cap clamps the day", plain, 148, 2, 0},
		{"cap clamps the bonus", day7, 130, 5, 15},
		{"cap leaves the bonus nothing", day7, 145, 5, 0},
		{"cap reached", day7, 150, 0, 0},
		{"over the cap", plain, 170, 0, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			day, bonus := earn.Default.StreakPoints(tc.step, tc.earned)
			if day != tc.day || bonus != tc.bonus {
				t.Errorf("StreakPoints = %d, %d; want %d, %d", day, bonus, tc.day, tc.bonus)
			}
		})
	}
}

func TestCountedOpen(t *testing.T) {
	st := earn.Default.Streak
	secs := func(n int) earn.AppOpened { return earn.AppOpened{ForegroundSeconds: &n} }
	if st.Counted(earn.AppOpened{}) || st.Counted(secs(2)) || !st.Counted(secs(3)) || !st.Counted(secs(600)) {
		t.Error("a counted open is at least 3 s in the foreground")
	}
}

func TestStreakKeysAndWeeks(t *testing.T) {
	if got := earn.StreakRuleKey(d(25), "42", 2); got != "streak:2026-11-25:earn:42:2" {
		t.Errorf("rule key = %s", got)
	}
	for _, day := range []time.Time{d(23), d(26), d(29)} {
		if !earn.WeekStart(day).Equal(d(23)) {
			t.Errorf("WeekStart(%s) = %s", day, earn.WeekStart(day))
		}
	}
	if !earn.WeekStart(d(30)).Equal(d(30)) {
		t.Error("Monday starts its own week")
	}
	if earn.Default.Streak.StreakLookbackDays() < 5 {
		t.Error("the reminder must look back at least as far as freezes can save")
	}
}

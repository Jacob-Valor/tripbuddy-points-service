package monitor

import (
	"strings"
	"testing"
	"time"
)

// lao returns the instant of a Lao wall-clock time (UTC+7).
func lao(y int, m time.Month, d, h, mi int) time.Time {
	return time.Date(y, m, d, h, mi, 0, 0, time.UTC).Add(-7 * time.Hour)
}

func date(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

// Monday 23 Nov 2026, 10:00 Lao.
var monday10 = lao(2026, 11, 23, 10, 0)

func fingerprints(r Result) []string {
	var out []string
	for _, b := range r.Breaches {
		out = append(out, b.Fingerprint)
	}
	return out
}

func TestEvaluateRules(t *testing.T) {
	s := Default
	quiet := Metrics{LastEventAt: monday10.Add(-10 * time.Minute)}
	tests := []struct {
		name string
		now  time.Time
		m    func(*Metrics)
		want []string
		sev  Severity
		skip bool // events_stalled not checked at this hour
	}{
		{name: "quiet", now: monday10, m: func(*Metrics) {}},
		// points_spike: 3× the 7-day same-hour average and > 1000.
		{name: "spike breach", now: monday10, m: func(m *Metrics) { m.EarnSpikeWindow, m.EarnSpikeHistory = 1001, 7*300 }, want: []string{RulePointsSpike}, sev: P1},
		{name: "spike at 3x is not a breach", now: monday10, m: func(m *Metrics) { m.EarnSpikeWindow, m.EarnSpikeHistory = 1200, 7*400 }},
		{name: "spike under the floor", now: monday10, m: func(m *Metrics) { m.EarnSpikeWindow, m.EarnSpikeHistory = 1000, 0 }},
		{name: "spike with no history", now: monday10, m: func(m *Metrics) { m.EarnSpikeWindow = 1001 }, want: []string{RulePointsSpike}, sev: P1},
		// wallet_ledger_mismatch.
		{name: "mismatch breach", now: monday10, m: func(m *Metrics) { m.MismatchedWallets = 1 }, want: []string{RuleWalletLedgerMismatch}, sev: P1},
		// points_day_high: > 150% of the 7-day daily average and > 1000.
		{name: "day high breach", now: monday10, m: func(m *Metrics) { m.EarnToday, m.EarnDayHistory = 1501, 7*1000 }, want: []string{RulePointsDayHigh}, sev: P2},
		{name: "day high at 150% is not a breach", now: monday10, m: func(m *Metrics) { m.EarnToday, m.EarnDayHistory = 1500, 7*1000 }},
		{name: "day high under the floor", now: monday10, m: func(m *Metrics) { m.EarnToday = 1000 }},
		// cap_streak: three Lao days in a row, one alert per user.
		{name: "cap streak breach", now: monday10, m: func(m *Metrics) {
			m.CappedDays = map[string][]time.Time{
				"u2": {date(2026, 11, 23), date(2026, 11, 21), date(2026, 11, 22), date(2026, 11, 22)},
				"u1": {date(2026, 11, 20), date(2026, 11, 21), date(2026, 11, 22)},
			}
		}, want: []string{RuleCapStreak + ":u1", RuleCapStreak + ":u2"}, sev: P2},
		{name: "cap streak with a gap", now: monday10, m: func(m *Metrics) {
			m.CappedDays = map[string][]time.Time{"u1": {date(2026, 11, 20), date(2026, 11, 21), date(2026, 11, 23)}}
		}},
		// events_stalled: none for 2 h, 07:00–23:00 Lao.
		{name: "stalled breach", now: monday10, m: func(m *Metrics) { m.LastEventAt = monday10.Add(-2*time.Hour - time.Second) }, want: []string{RuleEventsStalled}, sev: P2},
		{name: "stalled at exactly 2h is not a breach", now: monday10, m: func(m *Metrics) { m.LastEventAt = monday10.Add(-2 * time.Hour) }},
		{name: "no events this week is not a stall", now: monday10, m: func(m *Metrics) { m.LastEventAt = time.Time{} }},
		{name: "stall at 06:59 Lao not checked", now: lao(2026, 11, 23, 6, 59), m: func(m *Metrics) { m.LastEventAt = monday10.Add(-24 * time.Hour) }, skip: true},
		{name: "stall at 23:00 Lao not checked", now: lao(2026, 11, 23, 23, 0), m: func(m *Metrics) { m.LastEventAt = monday10.Add(-24 * time.Hour) }, skip: true},
		{name: "stall at 07:00 Lao checked", now: lao(2026, 11, 23, 7, 0), m: func(m *Metrics) { m.LastEventAt = monday10.Add(-24 * time.Hour) }, want: []string{RuleEventsStalled}, sev: P2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := quiet
			tt.m(&m)
			r := s.Evaluate(tt.now, m)
			got := fingerprints(r)
			if strings.Join(got, ",") != strings.Join(tt.want, ",") {
				t.Fatalf("breaches = %v, want %v", got, tt.want)
			}
			for _, b := range r.Breaches {
				if b.Severity != tt.sev || b.Summary == "" || !strings.HasPrefix(b.Fingerprint, b.Rule) {
					t.Errorf("breach %+v: want severity %s, a summary and a rule-prefixed fingerprint", b, tt.sev)
				}
			}
			if skipped := r.Skipped[RuleEventsStalled]; skipped != tt.skip {
				t.Errorf("events_stalled skipped = %v, want %v", skipped, tt.skip)
			}
		})
	}
}

func TestWindows(t *testing.T) {
	s := Default
	cur, hist := s.SpikeWindows(monday10)
	if !cur.To.Equal(monday10) || cur.To.Sub(cur.From) != time.Hour || len(hist) != 7 {
		t.Fatalf("spike windows %v %v", cur, hist)
	}
	if !hist[6].To.Equal(monday10.AddDate(0, 0, -7)) || hist[6].To.Sub(hist[6].From) != time.Hour {
		t.Errorf("7th history window %v", hist[6])
	}
	// 00:30 Lao on the 23rd is 17:30 UTC on the 22nd; the Lao day starts at 17:00 UTC.
	now := lao(2026, 11, 23, 0, 30)
	today, days := s.DayWindows(now)
	start := time.Date(2026, 11, 22, 17, 0, 0, 0, time.UTC)
	if !today.From.Equal(start) || !today.To.Equal(now) || !days.To.Equal(start) || !days.From.Equal(start.AddDate(0, 0, -7)) {
		t.Errorf("day windows %v %v", today, days)
	}
	if got := s.CapStreakSince(now); !got.Equal(date(2026, 11, 20)) {
		t.Errorf("cap streak since %v", got)
	}
	if got := s.StallSince(now); !got.Equal(now.AddDate(0, 0, -7)) {
		t.Errorf("stall since %v", got)
	}
}

func TestInP2Window(t *testing.T) {
	s := Default
	for _, tt := range []struct {
		at   time.Time
		want bool
	}{
		{lao(2026, 11, 23, 7, 59), false}, // Monday
		{lao(2026, 11, 23, 8, 0), true},
		{lao(2026, 11, 23, 17, 59), true},
		{lao(2026, 11, 23, 18, 0), false},
		{lao(2026, 11, 27, 12, 0), true},  // Friday
		{lao(2026, 11, 28, 12, 0), false}, // Saturday
		{lao(2026, 11, 29, 12, 0), false}, // Sunday
		// 02:00 UTC Monday is 09:00 Lao Monday; 23:00 UTC Sunday is 06:00 Lao Monday.
		{time.Date(2026, 11, 23, 2, 0, 0, 0, time.UTC), true},
		{time.Date(2026, 11, 22, 23, 0, 0, 0, time.UTC), false},
	} {
		if got := s.InP2Window(tt.at); got != tt.want {
			t.Errorf("InP2Window(%v) = %v, want %v", tt.at, got, tt.want)
		}
	}
}

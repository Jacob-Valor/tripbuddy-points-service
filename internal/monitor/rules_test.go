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

func TestEvaluateAdminRules(t *testing.T) {
	s := Default
	laoMidnight := time.Date(2026, 11, 22, 17, 0, 0, 0, time.UTC) // 00:00 Lao on Monday 23 Nov
	unapproved := func(id, amount int64) AdminEntry {
		return AdminEntry{EntryID: id, Amount: amount, CreatedAt: monday10, Problem: "no_approval_id"}
	}
	by := func(admin string, amount int64, at time.Time) AdminEntry {
		return AdminEntry{EntryID: 5, Amount: amount, CreatedAt: at, RequestedBy: admin}
	}
	const unapprovedFP, dayFP = RuleUnapprovedAdminChange + ":", RuleAdminAdjustDayHigh + ":"
	tests := []struct {
		name    string
		entries []AdminEntry
		want    []string
	}{
		// unapproved_admin_change: |amount| > 1000 without a second person, one alert per entry.
		{"unapproved at the threshold", []AdminEntry{unapproved(987654, 1000)}, nil},
		{"unapproved above the threshold", []AdminEntry{unapproved(987654, 1001)}, []string{unapprovedFP + "987654"}},
		{"unapproved debit at the threshold", []AdminEntry{unapproved(987654, -1000)}, nil},
		{"unapproved debit above the threshold", []AdminEntry{unapproved(987654, -1001)}, []string{unapprovedFP + "987654"}},
		{"second person approved", []AdminEntry{{EntryID: 987654, Amount: 50000, CreatedAt: monday10}}, nil},
		{"one alert per entry", []AdminEntry{unapproved(987655, 2000), unapproved(987656, -5000)},
			[]string{unapprovedFP + "987655", unapprovedFP + "987656"}},
		// admin_adjust_day_high: one requester's |amount| on a Lao day > 3000.
		{"admin day at 3000", []AdminEntry{by("staff-a", 2000, monday10), by("staff-a", -1000, monday10)}, nil},
		{"admin day at 3001, both directions", []AdminEntry{by("staff-a", 2001, monday10), by("staff-a", -1000, monday10)},
			[]string{dayFP + "staff-a:2026-11-23"}},
		{"admin day split at Lao midnight", []AdminEntry{by("staff-a", 2000, laoMidnight.Add(-time.Second)), by("staff-a", 1001, laoMidnight)}, nil},
		{"Lao day starts at 17:00 UTC", []AdminEntry{by("staff-a", 2000, laoMidnight), by("staff-a", 1001, laoMidnight.Add(time.Hour))},
			[]string{dayFP + "staff-a:2026-11-23"}},
		{"16:59:59 UTC is the previous Lao day", []AdminEntry{by("staff-a", -3001, laoMidnight.Add(-time.Second))},
			[]string{dayFP + "staff-a:2026-11-22"}},
		{"per admin", []AdminEntry{by("staff-a", 2000, monday10), by("staff-b", 2000, monday10)}, nil},
		{"one alert per admin and day", []AdminEntry{by("staff-b", 3001, monday10), by("staff-a", 3001, monday10), by("staff-a", 3001, laoMidnight.Add(-time.Hour))},
			[]string{dayFP + "staff-a:2026-11-22", dayFP + "staff-a:2026-11-23", dayFP + "staff-b:2026-11-23"}},
		{"entries no request applied count for nobody", []AdminEntry{{Amount: 900, CreatedAt: monday10}, {Amount: 900, CreatedAt: monday10},
			{Amount: 900, CreatedAt: monday10}, {Amount: 900, CreatedAt: monday10}}, nil},
		{"both rules", []AdminEntry{{EntryID: 987654, Amount: 3001, CreatedAt: monday10, RequestedBy: "staff-a", Problem: "approval_not_required"}},
			[]string{unapprovedFP + "987654", dayFP + "staff-a:2026-11-23"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := s.Evaluate(monday10, Metrics{LastEventAt: monday10, AdminEntries: tt.entries})
			if got := fingerprints(r); strings.Join(got, ",") != strings.Join(tt.want, ",") {
				t.Fatalf("breaches = %v, want %v", got, tt.want)
			}
			for _, b := range r.Breaches {
				// The id the alert is about: the entry, or the admin (the Lao date is not an id).
				id, _, _ := strings.Cut(b.Subject, ":")
				sev := P1
				if b.Rule == RuleAdminAdjustDayHigh {
					sev = P2
				}
				e := b.Event(monday10)
				switch {
				case b.Severity != sev:
					t.Errorf("%s: severity %s, want %s", b.Fingerprint, b.Severity, sev)
				case !strings.Contains(b.Summary, id):
					t.Errorf("%s: on-call summary %q lacks %q", b.Fingerprint, b.Summary, id)
				case strings.Contains(b.PublicSummary, id) || strings.Contains(e.Summary+e.Fingerprint, id):
					t.Errorf("%s: %q leaves the service in %+v", b.Fingerprint, id, e)
				}
			}
		})
	}
}

func TestAdminSince(t *testing.T) {
	// 00:30 Lao on the 23rd: today and the 7 Lao days before it, from 00:00 Lao on the 16th.
	if got, want := Default.AdminSince(lao(2026, 11, 23, 0, 30)), lao(2026, 11, 16, 0, 0); !got.Equal(want) {
		t.Errorf("AdminSince = %v, want %v", got, want)
	}
}

// review_queue_old: P2 when the oldest pending review queue item waited more than 36 h (Spec §6).
func TestEvaluateReviewQueue(t *testing.T) {
	quiet := Metrics{LastEventAt: monday10} // events flowing: only the review rule can fire
	for _, tc := range []struct {
		name   string
		oldest time.Time
		breach bool
	}{
		{"empty queue", time.Time{}, false},
		{"35 h", monday10.Add(-35 * time.Hour), false},
		{"exactly 36 h", monday10.Add(-36 * time.Hour), false},
		{"36 h 1 min", monday10.Add(-36*time.Hour - time.Minute), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := quiet
			m.ReviewQueueOldest, m.ReviewQueuePending = tc.oldest, 4
			var got *Breach
			for _, b := range Default.Evaluate(monday10, m).Breaches {
				if b.Rule == RuleReviewQueueOld {
					got = &b
				}
			}
			if (got != nil) != tc.breach {
				t.Fatalf("breach %+v, want %v", got, tc.breach)
			}
			if got != nil && (got.Severity != P2 || got.Fingerprint != RuleReviewQueueOld || !strings.Contains(got.Summary, "4 items pending")) {
				t.Errorf("breach = %+v", got)
			}
		})
	}
}

// review_escalated (flagged past 48 h, Spec §4.4) and review_spotcheck_late (spot-check undecided past
// 5 days after writing): P2, strictly more than the due time, the count from the store in the message.
func TestEvaluateReviewDue(t *testing.T) {
	quiet := Metrics{LastEventAt: monday10}
	for _, tc := range []struct {
		name  string
		rule  string
		set   func(m *Metrics, at time.Time)
		at    time.Time
		want  bool
		count string
	}{
		{"no flagged", RuleReviewEscalated, func(*Metrics, time.Time) {}, time.Time{}, false, ""},
		{"flagged 47 h", RuleReviewEscalated, flaggedAt, monday10.Add(-47 * time.Hour), false, ""},
		{"flagged exactly 48 h", RuleReviewEscalated, flaggedAt, monday10.Add(-48 * time.Hour), false, ""},
		{"flagged 48 h 1 min", RuleReviewEscalated, flaggedAt, monday10.Add(-48*time.Hour - time.Minute), true, "(escalated): 2;"},
		{"no spot-check", RuleReviewSpotCheckLate, func(*Metrics, time.Time) {}, time.Time{}, false, ""},
		{"written 4 days 23 h", RuleReviewSpotCheckLate, spotWrittenAt, monday10.Add(-119 * time.Hour), false, ""},
		{"written exactly 5 days", RuleReviewSpotCheckLate, spotWrittenAt, monday10.Add(-120 * time.Hour), false, ""},
		{"written 5 days 1 min", RuleReviewSpotCheckLate, spotWrittenAt, monday10.Add(-120*time.Hour - time.Minute), true, "after writing: 3;"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := quiet
			tc.set(&m, tc.at)
			var got *Breach
			for _, b := range Default.Evaluate(monday10, m).Breaches {
				if b.Rule == tc.rule {
					got = &b
				}
			}
			if (got != nil) != tc.want {
				t.Fatalf("breach %+v, want %v", got, tc.want)
			}
			if got != nil && (got.Severity != P2 || got.Fingerprint != tc.rule || !strings.Contains(got.Summary, tc.count)) {
				t.Errorf("breach = %+v", got)
			}
		})
	}
}

func flaggedAt(m *Metrics, at time.Time)     { m.ReviewFlaggedOldest, m.ReviewEscalated = at, 2 }
func spotWrittenAt(m *Metrics, at time.Time) { m.ReviewSpotCheckOldest, m.ReviewSpotCheckLate = at, 3 }

// The spot-check message names the lock the settings carry, not a hard-coded default.
func TestReviewSpotCheckLateNamesTheLock(t *testing.T) {
	s := Default
	s.ReviewLock = 10 * 24 * time.Hour
	m := Metrics{LastEventAt: monday10}
	spotWrittenAt(&m, monday10.Add(-6*24*time.Hour))
	for _, b := range s.Evaluate(monday10, m).Breaches {
		if b.Rule == RuleReviewSpotCheckLate {
			if !strings.Contains(b.Summary, "points unlock 10 days after writing") {
				t.Errorf("summary = %q", b.Summary)
			}
			return
		}
	}
	t.Fatal("no review_spotcheck_late breach")
}

// The store's cutoffs are the due times: queued or written strictly before them is past due.
func TestReviewDueCutoffs(t *testing.T) {
	if got, want := Default.ReviewEscalatedBefore(monday10), monday10.Add(-48*time.Hour); !got.Equal(want) {
		t.Errorf("ReviewEscalatedBefore = %v, want %v", got, want)
	}
	if got, want := Default.ReviewSpotCheckLateBefore(monday10), monday10.AddDate(0, 0, -5); !got.Equal(want) {
		t.Errorf("ReviewSpotCheckLateBefore = %v, want %v", got, want)
	}
}

// One P1 alert per creator payout batch and problem (intent 0043); the public text drops the batch.
func TestPayoutTotalMismatch(t *testing.T) {
	m := Metrics{PayoutMismatches: []PayoutMismatch{
		{BatchID: "b-1", Problem: "export_total", Approved: 270_000, Lines: 270_000},
		{BatchID: "b-1", Problem: "recorded_total", Approved: 270_000, Lines: 270_000, Recorded: 300_000},
	}}
	var got []Breach
	for _, b := range Default.Evaluate(monday10, m).Breaches {
		if b.Rule == RulePayoutTotalMismatch {
			got = append(got, b)
		}
	}
	if len(got) != 2 || got[0].Fingerprint != "payout_total_mismatch:b-1:export_total" || got[0].Severity != P1 ||
		got[1].Fingerprint != "payout_total_mismatch:b-1:recorded_total" || strings.Contains(got[1].PublicSummary, "b-1") ||
		!strings.Contains(got[1].Summary, "recorded 300000 LAK") {
		t.Errorf("breaches = %+v", got)
	}
}

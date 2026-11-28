// Package monitor watches the ledger and raises alerts (Spec §6, docs/spec-source.md; intent 0002).
// Pure rules and lifecycle decisions: no net/http, no SQL. Storage goes through Store
// (internal/monitor/pgstore, reading the ledger's v_* views only); delivery through Sink (LogSink,
// or internal/monitor/notify: Telegram + Telbiz SMS).
package monitor

import (
	"fmt"
	"slices"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
)

type Severity string

const (
	P1 Severity = "P1"
	P2 Severity = "P2"
)

const (
	RulePointsSpike          = "points_spike"
	RuleWalletLedgerMismatch = "wallet_ledger_mismatch"
	RulePointsDayHigh        = "points_day_high"
	RuleCapStreak            = "cap_streak"
	RuleEventsStalled        = "events_stalled"
)

// Settings holds the bracketed values of spec requirement 6 and the timing of 5, 8 and 9.
type Settings struct {
	Interval   time.Duration
	AckTimeout time.Duration // P1 unacknowledged this long → SMS

	// points_spike: earn in the last SpikeWindow > SpikeFactor × the average of the same window on
	// each of the previous SpikeHistoryDays days, and > SpikeMinPoints.
	SpikeWindow      time.Duration
	SpikeHistoryDays int
	SpikeFactor      int64
	SpikeMinPoints   int64

	// points_day_high: earn so far today (Lao) > DayHighPercent % of the daily average of the
	// previous DayHighHistoryDays Lao days, and > DayHighMinPoints.
	DayHighHistoryDays int
	DayHighPercent     int64
	DayHighMinPoints   int64

	// cap_streak: counting earn reached DailyCap on CapStreakDays Lao days in a row.
	DailyCap           int
	CountingCategories []string
	CapStreakDays      int

	// events_stalled: events arrived in the last StallActivityDays days but none for StallAfter,
	// checked only from StallFromHour to StallToHour Lao time.
	StallAfter        time.Duration
	StallActivityDays int
	StallFromHour     int
	StallToHour       int

	// P2 messages go out Monday–Friday from P2FromHour to P2ToHour Lao time.
	P2FromHour int
	P2ToHour   int
}

// Default is spec 0002.
var Default = Settings{
	Interval:           5 * time.Minute,
	AckTimeout:         15 * time.Minute,
	SpikeWindow:        time.Hour,
	SpikeHistoryDays:   7,
	SpikeFactor:        3,
	SpikeMinPoints:     1000,
	DayHighHistoryDays: 7,
	DayHighPercent:     150,
	DayHighMinPoints:   1000,
	DailyCap:           earn.Default.DailyCap,
	CountingCategories: earn.Default.CountingCategories,
	CapStreakDays:      3,
	StallAfter:         2 * time.Hour,
	StallActivityDays:  7,
	StallFromHour:      7,
	StallToHour:        23,
	P2FromHour:         8,
	P2ToHour:           18,
}

// Window is the half-open time range [From, To).
type Window struct{ From, To time.Time }

func (s Settings) SpikeWindows(now time.Time) (current Window, history []Window) {
	current = Window{From: now.Add(-s.SpikeWindow), To: now}
	for d := 1; d <= s.SpikeHistoryDays; d++ {
		history = append(history, Window{From: current.From.AddDate(0, 0, -d), To: current.To.AddDate(0, 0, -d)})
	}
	return current, history
}

// DayWindows returns today so far (Lao day) and the previous DayHighHistoryDays full Lao days.
func (s Settings) DayWindows(now time.Time) (today, history Window) {
	start := earn.LaoMidnight(now)
	return Window{From: start, To: now}, Window{From: start.AddDate(0, 0, -s.DayHighHistoryDays), To: start}
}

// CapStreakSince is the first Lao day (midnight UTC of that date) the cap_streak rule reads: a
// streak ending today or yesterday fits in the CapStreakDays+1 days from it.
func (s Settings) CapStreakSince(now time.Time) time.Time {
	return earn.LaoDay(now).AddDate(0, 0, -s.CapStreakDays)
}

// StallSince is the oldest event time the events_stalled rule reads.
func (s Settings) StallSince(now time.Time) time.Time {
	return now.AddDate(0, 0, -s.StallActivityDays)
}

func (s Settings) InP2Window(now time.Time) bool {
	t := now.In(earn.Lao)
	if t.Weekday() == time.Saturday || t.Weekday() == time.Sunday {
		return false
	}
	return t.Hour() >= s.P2FromHour && t.Hour() < s.P2ToHour
}

// Metrics is what the rules read from the database at one instant.
type Metrics struct {
	EarnSpikeWindow  int64 // earn in the current spike window
	EarnSpikeHistory int64 // earn in the same window, summed over the history days
	EarnToday        int64
	EarnDayHistory   int64 // earn summed over the history days
	// MismatchedWallets counts wallets whose cache disagrees with the ledger (reconcile).
	MismatchedWallets int
	// CappedDays lists, per user, the Lao days since CapStreakSince on which the cap was reached.
	CappedDays map[string][]time.Time
	// LastEventAt is the latest event received since StallSince; zero when none.
	LastEventAt time.Time
}

// Breach is one rule found breached; Fingerprint is the rule plus its subject (if any).
type Breach struct {
	Fingerprint string
	Rule        string
	Severity    Severity
	Summary     string
	// Subject is the user (or other id) the breach is about; empty for service-wide rules.
	Subject string
	// PublicSummary is Summary without the subject: what may leave the service (BreachEvent).
	PublicSummary string
}

// Rule is one rule Evaluate can raise and its on-call playbook: "§n.n <name>" in Playbooks
// (docs/spec-source.md), or "ops/monitor.md <heading>" while Playbooks has no section for it.
// No alert without a playbook (Tech stack §9.3, T38): bands_test.go fails on an empty one.
type Rule struct {
	ID       string
	Playbook string
}

// Rules lists every rule Evaluate can raise; ops/bands.yaml names each one with its playbook
// (bands_test.go).
var Rules = []Rule{
	{RulePointsSpike, "§4.1 points_spike"},
	{RuleWalletLedgerMismatch, "§4.2 wallet_ledger_mismatch"},
	{RulePointsDayHigh, "ops/monitor.md points_day_high"},
	{RuleCapStreak, "ops/monitor.md cap_streak"},
	{RuleEventsStalled, "§4.3 events_stalled"},
}

// Playbook is the playbook reference of rule; "" for a rule the monitor no longer has.
func Playbook(rule string) string {
	for _, r := range Rules {
		if r.ID == rule {
			return r.Playbook
		}
	}
	return ""
}

// Result is one evaluation. Rules in Skipped were not checked (outside their hours): their open
// alerts are left as they are instead of being resolved.
type Result struct {
	Breaches []Breach
	Skipped  map[string]bool
}

func (s Settings) Evaluate(now time.Time, m Metrics) Result {
	r := Result{Skipped: map[string]bool{}}
	// public is the summary without the subject; "" means summary carries none.
	add := func(rule string, sev Severity, subject, summary, public string) {
		fp := rule
		if subject != "" {
			fp += ":" + subject
		}
		if public == "" {
			public = summary
		}
		r.Breaches = append(r.Breaches, Breach{Fingerprint: fp, Rule: rule, Severity: sev, Summary: summary, Subject: subject, PublicSummary: public})
	}

	days := int64(s.SpikeHistoryDays)
	if m.EarnSpikeWindow > s.SpikeMinPoints && m.EarnSpikeWindow*days > s.SpikeFactor*m.EarnSpikeHistory {
		add(RulePointsSpike, P1, "", fmt.Sprintf("%d earn points in the last %s; same hour over the previous %d days averaged %d.",
			m.EarnSpikeWindow, s.SpikeWindow, days, m.EarnSpikeHistory/days), "")
	}

	if m.MismatchedWallets > 0 {
		add(RuleWalletLedgerMismatch, P1, "", fmt.Sprintf("%d wallets disagree with the ledger (run `/reconcile`).", m.MismatchedWallets), "")
	}

	days = int64(s.DayHighHistoryDays)
	if m.EarnToday > s.DayHighMinPoints && m.EarnToday*100*days > s.DayHighPercent*m.EarnDayHistory {
		add(RulePointsDayHigh, P2, "", fmt.Sprintf("%d earn points so far today (Lao); the previous %d days averaged %d a day.",
			m.EarnToday, days, m.EarnDayHistory/days), "")
	}

	users := make([]string, 0, len(m.CappedDays))
	for u := range m.CappedDays {
		users = append(users, u)
	}
	slices.Sort(users)
	for _, u := range users {
		if longestRun(m.CappedDays[u]) >= s.CapStreakDays {
			add(RuleCapStreak, P2, u, fmt.Sprintf("User %s reached the %d/day cap on %d Lao days in a row.", u, s.DailyCap, s.CapStreakDays),
				fmt.Sprintf("A user reached the %d/day cap on %d Lao days in a row (user id withheld; see monitor_alerts).", s.DailyCap, s.CapStreakDays))
		}
	}

	if h := now.In(earn.Lao).Hour(); h < s.StallFromHour || h >= s.StallToHour {
		r.Skipped[RuleEventsStalled] = true
	} else if !m.LastEventAt.IsZero() && now.Sub(m.LastEventAt) > s.StallAfter {
		add(RuleEventsStalled, P2, "", fmt.Sprintf("No events for %s (last at %s Lao).",
			now.Sub(m.LastEventAt).Truncate(time.Minute), m.LastEventAt.In(earn.Lao).Format("2006-01-02 15:04")), "")
	}
	return r
}

// longestRun is the longest run of consecutive calendar days in days (any order, duplicates allowed).
func longestRun(days []time.Time) int {
	sorted := slices.Clone(days)
	slices.SortFunc(sorted, func(a, b time.Time) int { return a.Compare(b) })
	sorted = slices.CompactFunc(sorted, func(a, b time.Time) bool { return a.Equal(b) })
	best, run := 0, 0
	for i, d := range sorted {
		if i > 0 && sorted[i-1].AddDate(0, 0, 1).Equal(d) {
			run++
		} else {
			run = 1
		}
		best = max(best, run)
	}
	return best
}

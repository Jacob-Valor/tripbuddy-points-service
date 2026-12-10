// Package monitor watches the ledger and raises alerts (Spec §6, docs/spec-source.md; intent 0002).
// Pure rules and lifecycle decisions: no net/http, no SQL. Storage goes through Store
// (internal/monitor/pgrepo, reading the ledger's v_* views only); delivery through Sink (LogSink,
// or internal/monitor/notify: Telegram + Telbiz SMS).
package monitor

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
)

type Severity string

const (
	P1 Severity = "P1"
	P2 Severity = "P2"
)

const (
	RulePointsSpike           = "points_spike"
	RuleWalletLedgerMismatch  = "wallet_ledger_mismatch"
	RulePointsDayHigh         = "points_day_high"
	RuleCapStreak             = "cap_streak"
	RuleEventsStalled         = "events_stalled"
	RuleUnapprovedAdminChange = "unapproved_admin_change"
	RuleAdminAdjustDayHigh    = "admin_adjust_day_high"
	RuleReviewQueueOld        = "review_queue_old"
	RuleVendorSpike           = "vendor_spike"
	RuleVendorDayHigh         = "vendor_day_high"
	RuleVoucherUserDayHigh    = "voucher_user_day_high"
	RuleReviewEscalated       = "review_escalated"
	RuleReviewSpotCheckLate   = "review_spotcheck_late"
	RulePayoutTotalMismatch   = "payout_total_mismatch"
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

	// unapproved_admin_change: an admin entry whose |amount| > ApprovalThreshold has no second
	// person's approval. The staff API's ADJUST_APPROVAL_THRESHOLD (config.LoadMonitor reads it too).
	ApprovalThreshold int64
	// admin_adjust_day_high: one requesting admin's applied adjustments on a Lao day, summed by
	// |amount|, > AdminDayHighPoints.
	AdminDayHighPoints int64
	// Both admin rules read the entries of today and the previous AdminLookbackDays Lao days: the
	// ledger is append-only, so an alert resolves only when its entry or day leaves this window, and
	// a P2 opened on a Friday evening is still open when the P2 window opens on Monday.
	AdminLookbackDays int

	// review_queue_old: the oldest review queue item (flagged or spot-check, v_review_queue) has
	// waited more than ReviewQueueMaxAge (Spec §6 P2, Appendix A "review queue 36 h"; intent 0050).
	ReviewQueueMaxAge time.Duration
	// Voucher rules (intent 0055, Spec §6): see vouchers.go.
	VoucherSettings
	// review_escalated: flagged reviews waited more than ReviewEscalateAfter since they were queued
	// (Spec §4.4 "If items wait > 48 h … the rest are escalated"). The staff queue marks the same
	// items overdue (earn.ReviewSettings.FlaggedDueAfter is the one value).
	ReviewEscalateAfter time.Duration
	// review_spotcheck_late: spot-check items still undecided more than ReviewSpotCheckLateAfter after
	// the review was written (Spec §4.4 "within [5] days of writing"; points unlock at 7 days).
	ReviewSpotCheckLateAfter time.Duration
	// ReviewLock is how long after writing a review's points stay locked; the spot-check message
	// names it (earn.ReviewSettings.Lock is the one value).
	ReviewLock time.Duration

	// An open alert of an External rule not re-sent for ExternalStaleAfter resolves (3× the
	// [10 min] re-send interval the reporting service keeps while the rule fires), so a sender that
	// died cannot leave it open forever.
	ExternalStaleAfter time.Duration
}

// Default is spec 0002; the admin rules' values are spec 0023, the voucher rules' spec 0055 (Spec App. A).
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
	ApprovalThreshold:  1000,
	AdminDayHighPoints: 3000,
	AdminLookbackDays:  7,
	ReviewQueueMaxAge:  36 * time.Hour,
	// The review queue's due times (intent 0050), one definition with the staff list's overdue.
	ReviewEscalateAfter:      earn.DefaultReview.FlaggedDueAfter,
	ReviewSpotCheckLateAfter: earn.DefaultReview.SpotCheckDueAfter,
	ReviewLock:               earn.DefaultReview.Lock,
	ExternalStaleAfter:       30 * time.Minute,
	VoucherSettings:          DefaultVoucher,
}

// ReviewEscalatedBefore and ReviewSpotCheckLateBefore are the cutoffs the store counts with: an item
// queued (flagged) or written (spot-check) before them is past its due time at now.
func (s Settings) ReviewEscalatedBefore(now time.Time) time.Time {
	return now.Add(-s.ReviewEscalateAfter)
}

func (s Settings) ReviewSpotCheckLateBefore(now time.Time) time.Time {
	return now.Add(-s.ReviewSpotCheckLateAfter)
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

// AdminSince is the first instant the admin rules read: a Lao midnight, so every day summed is whole.
func (s Settings) AdminSince(now time.Time) time.Time {
	return earn.LaoMidnight(now).AddDate(0, 0, -s.AdminLookbackDays)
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
	// AdminEntries are the admin-initiated ledger entries created since AdminSince.
	AdminEntries []AdminEntry
	// ReviewQueueOldest is when the oldest pending review queue item was queued; zero when none.
	ReviewQueueOldest time.Time
	// ReviewQueuePending counts the pending review queue items.
	ReviewQueuePending int
	// Voucher rules' counts (vouchers.go).
	VoucherMetrics
	// ReviewFlaggedOldest is when the oldest flagged review was queued; zero when none.
	// ReviewEscalated counts the flagged ones queued before ReviewEscalatedBefore.
	ReviewFlaggedOldest time.Time
	ReviewEscalated     int
	// ReviewSpotCheckOldest is when the oldest undecided spot-check item's review was written; zero
	// when none. ReviewSpotCheckLate counts those written before ReviewSpotCheckLateBefore.
	ReviewSpotCheckOldest time.Time
	ReviewSpotCheckLate   int
	// PayoutMismatches are the creator payout batches whose file, lines or payout rows disagree
	// with the approved total (v_payout_batch_mismatch, intent 0043).
	PayoutMismatches []PayoutMismatch
}

// PayoutMismatch is one row of v_payout_batch_mismatch: one batch and one problem.
type PayoutMismatch struct {
	BatchID  string
	Problem  string // export_total, lines_total, recorded_total, payout_amount, payout_without_batch
	Approved int64  // 0 when the batch is not approved (payout_without_batch)
	Lines    int64
	Recorded int64
}

// AdminEntry is one admin-initiated ledger entry (v_admin_entries).
type AdminEntry struct {
	EntryID   int64
	Amount    int64 // signed: credits and debits both count by |amount|
	CreatedAt time.Time
	// RequestedBy is the staff member whose adjustment request applied the entry; "" when none did.
	RequestedBy string
	// Problem says why no second person approved the entry (v_admin_entries.approval_problem, e.g.
	// no_approval_id); "" when one did.
	Problem string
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

// Rule is one rule the monitor can alert on (Evaluate's own, and External ones) and its on-call
// playbook: "§n.n <name>" in Playbooks (docs/spec-source.md), or "ops/monitor.md <heading>" while
// Playbooks has no section for it. No alert without a playbook (Tech stack §9.3, T38):
// bands_test.go fails on an empty one.
type Rule struct {
	ID       string
	Playbook string
}

// Rules lists every rule Evaluate can raise and every External rule; ops/bands.yaml names each one
// with its playbook (bands_test.go).
var Rules = []Rule{
	{RulePointsSpike, "§4.1 points_spike"},
	{RuleWalletLedgerMismatch, "§4.2 wallet_ledger_mismatch"},
	{RulePointsDayHigh, "ops/monitor.md points_day_high"},
	{RuleCapStreak, "ops/monitor.md cap_streak"},
	{RuleEventsStalled, "§4.3 events_stalled"},
	{RuleUnapprovedAdminChange, "ops/monitor.md unapproved_admin_change"},
	{RuleAdminAdjustDayHigh, "ops/monitor.md admin_adjust_day_high"},
	{RuleVendorSpike, "§4.7 vendor_spike"},
	{RuleVendorDayHigh, "ops/monitor.md vendor_day_high"},
	{RuleVoucherUserDayHigh, "ops/monitor.md voucher_user_day_high"},
	{RuleDeadLetter, "§4.6 dead_letter"},
	{RuleReviewQueueOld, "ops/monitor.md review_queue_old"},
	{RuleReviewEscalated, "ops/monitor.md review_escalated"},
	{RuleReviewSpotCheckLate, "ops/monitor.md review_spotcheck_late"},
	{RulePayoutTotalMismatch, "ops/monitor.md payout_total_mismatch"},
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

	for _, e := range m.AdminEntries {
		if e.Problem != "" && abs(e.Amount) > s.ApprovalThreshold {
			add(RuleUnapprovedAdminChange, P1, strconv.FormatInt(e.EntryID, 10),
				fmt.Sprintf("Admin entry %d: %+d points, above the %d second-approver threshold, has no second person's approval (%s).",
					e.EntryID, e.Amount, s.ApprovalThreshold, e.Problem),
				fmt.Sprintf("An admin entry of %+d points, above the %d second-approver threshold, has no second person's approval (%s; entry id withheld, see monitor_alerts).",
					e.Amount, s.ApprovalThreshold, e.Problem))
		}
	}

	type adminDay struct {
		admin string
		day   time.Time
	}
	sums := map[adminDay]int64{}
	for _, e := range m.AdminEntries {
		if e.RequestedBy != "" {
			sums[adminDay{e.RequestedBy, earn.LaoDay(e.CreatedAt)}] += abs(e.Amount)
		}
	}
	keys := make([]adminDay, 0, len(sums))
	for k := range sums {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b adminDay) int { return cmp.Or(strings.Compare(a.admin, b.admin), a.day.Compare(b.day)) })
	for _, k := range keys {
		if sum := sums[k]; sum > s.AdminDayHighPoints {
			day := k.day.Format(time.DateOnly)
			add(RuleAdminAdjustDayHigh, P2, k.admin+":"+day,
				fmt.Sprintf("Admin %s applied %d points of manual adjustments (both directions) on %s (Lao), above %d.", k.admin, sum, day, s.AdminDayHighPoints),
				fmt.Sprintf("One admin applied %d points of manual adjustments (both directions) on %s (Lao), above %d (admin id withheld; see monitor_alerts).",
					sum, day, s.AdminDayHighPoints))
		}
	}

	if !m.ReviewQueueOldest.IsZero() && now.Sub(m.ReviewQueueOldest) > s.ReviewQueueMaxAge {
		add(RuleReviewQueueOld, P2, "", fmt.Sprintf("The oldest review queue item has waited %s (more than %d h); %d items pending.",
			now.Sub(m.ReviewQueueOldest).Truncate(time.Minute), int(s.ReviewQueueMaxAge.Hours()), m.ReviewQueuePending), "")
	}
	s.evaluateVouchers(now, m.VoucherMetrics, add)
	// One alert per batch and problem (Spec §6 P1): a bank transfer may follow a wrong file.
	for _, p := range m.PayoutMismatches {
		add(RulePayoutTotalMismatch, P1, p.BatchID+":"+p.Problem, fmt.Sprintf(
			"Creator payout batch %s: %s (approved %d LAK, lines %d LAK, recorded %d LAK). Turn payout.all off first.",
			p.BatchID, p.Problem, p.Approved, p.Lines, p.Recorded), fmt.Sprintf(
			"Creator payout batch: %s (approved %d LAK, lines %d LAK, recorded %d LAK). Turn payout.all off first.",
			p.Problem, p.Approved, p.Lines, p.Recorded))
	}
	if !m.ReviewFlaggedOldest.IsZero() && now.Sub(m.ReviewFlaggedOldest) > s.ReviewEscalateAfter {
		add(RuleReviewEscalated, P2, "", fmt.Sprintf("Flagged reviews past %d h without a decision (escalated): %d; the oldest was queued %s ago.",
			int(s.ReviewEscalateAfter.Hours()), m.ReviewEscalated, now.Sub(m.ReviewFlaggedOldest).Truncate(time.Minute)), "")
	}
	if !m.ReviewSpotCheckOldest.IsZero() && now.Sub(m.ReviewSpotCheckOldest) > s.ReviewSpotCheckLateAfter {
		add(RuleReviewSpotCheckLate, P2, "", fmt.Sprintf("Spot-check items undecided more than %d days after writing: %d; the oldest was written %s ago (points unlock %d days after writing).",
			int(s.ReviewSpotCheckLateAfter.Hours()/24), m.ReviewSpotCheckLate, now.Sub(m.ReviewSpotCheckOldest).Truncate(time.Minute),
			int(s.ReviewLock.Hours()/24)), "")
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

func abs(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

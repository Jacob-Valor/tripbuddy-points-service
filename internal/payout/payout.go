// Package payout pays creators their cash (intent 0043): monthly and extra payout batches with a
// second approver, built from what each creator is owed in creator_earnings. Pure: storage goes
// through Tx and Repo (internal/payout/pgrepo), identity's payout accounts through Accounts; the
// Lao zone comes in with Settings.
package payout

import (
	"slices"
	"strings"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/audit"
	"github.com/paperplanehq/tripbuddy-points-service/internal/creator"
)

// Batch kinds (the creator_payout_batches.kind CHECK).
const (
	KindMonthly = "monthly"
	KindExtra   = "extra" // late corrections and failed transfers of a closed month
)

var Kinds = []string{KindMonthly, KindExtra}

// Batch statuses (the creator_payout_batches.status CHECK).
const (
	StatusPending   = "pending"
	StatusApproved  = "approved"
	StatusRejected  = "rejected"
	StatusWithdrawn = "withdrawn"
	StatusExpired   = "expired"
	StatusClosed    = "closed"
)

var Statuses = []string{StatusPending, StatusApproved, StatusRejected, StatusWithdrawn, StatusExpired, StatusClosed}

// batchMoves is the batch state machine; the guard trigger of migration 00066 allows the same.
var batchMoves = map[string][]string{
	StatusPending:  {StatusApproved, StatusRejected, StatusWithdrawn, StatusExpired},
	StatusApproved: {StatusClosed},
}

func batchCan(from, to string) bool { return slices.Contains(batchMoves[from], to) }

// Line statuses and cancel causes (the creator_payout_lines CHECKs).
const (
	LineOpen      = "open"
	LinePaid      = "paid"
	LineFailed    = "failed"
	LineCancelled = "cancelled"

	CauseBatchNotApproved = "batch_not_approved"
	CauseHold             = "hold"
	CauseBankChanged      = "bank_changed"
	CauseSuperseded       = "superseded"
)

var (
	LineStatuses = []string{LineOpen, LinePaid, LineFailed, LineCancelled}
	CancelCauses = []string{CauseBatchNotApproved, CauseHold, CauseBankChanged, CauseSuperseded}
)

// lineMove is one allowed line transition. causes are the cancel causes a move to cancelled may
// carry, or those a cancelled line must carry to move on.
type lineMove struct {
	from, to string
	causes   []string
}

// lineMoves is the line transition table; the guard trigger of migration 00066 allows the same.
var lineMoves = []lineMove{
	{LineOpen, LinePaid, nil},
	{LineOpen, LineFailed, nil},
	{LineOpen, LineCancelled, CancelCauses},
	{LineFailed, LinePaid, nil},
	{LineCancelled, LinePaid, []string{CauseHold, CauseBankChanged}},
}

// lineCan says whether l may move to to (with cause when to is cancelled).
func lineCan(l Line, to, cause string) bool {
	for _, m := range lineMoves {
		if m.from != l.Status || m.to != to {
			continue
		}
		switch {
		case to == LineCancelled:
			return slices.Contains(m.causes, cause)
		case l.Status == LineCancelled:
			return l.CancelCause != nil && slices.Contains(m.causes, *l.CancelCause)
		default:
			return true
		}
	}
	return false
}

// Reasons a creator is left out of a batch, in the order the build checks them (rules).
const (
	ReasonNotPayoutReady      = "not_payout_ready"
	ReasonHeld                = "held"
	ReasonOpenLine            = "open_line"
	ReasonNothingOwed         = "nothing_owed"
	ReasonDeletedBelowMinimum = "deleted_below_minimum"
	ReasonBelowMinimum        = "below_minimum"
	ReasonNoBankAccount       = "no_bank_account"
)

var Reasons = []string{ReasonNotPayoutReady, ReasonHeld, ReasonOpenLine, ReasonNothingOwed, ReasonDeletedBelowMinimum,
	ReasonBelowMinimum, ReasonNoBankAccount}

const (
	// BatchTTL: a batch still pending this long after it was built expires (Spec Appendix A, as
	// adjustments, the issue log and vendor payments).
	BatchTTL      = 72 * time.Hour
	SystemActor   = "system"
	ExpiredReason = "not decided within 72 h"

	DefaultListLimit = 50
	MaxListLimit     = 200
)

// Settings are the payout rules cmd/admin runs with (config.Admin).
type Settings struct {
	MinimumLAK         int64          // PAYOUT_MINIMUM_LAK [100,000] (Spec §5.1)
	DeletionMinimumLAK int64          // PAYOUT_DELETION_MINIMUM_LAK [20,000] (Spec §3.2)
	CarryMonths        int            // PAYOUT_CARRY_MONTHS [6]: below the minimum, paid anyway after this many
	BuildDay           int            // PAYOUT_BUILD_DAY [21]: a monthly batch for M from this Lao day of M+1
	LaunchDay          time.Time      // CREATOR_LAUNCH_DAY (intent 0041), for the migrated cash deadline
	DeletionGrace      time.Duration  // DELETION_GRACE_DAYS: a deletion is final once this has passed
	Loc                *time.Location // Asia/Vientiane
}

// Facts is what the build knows about one creator for month M, read under the creator's lock.
type Facts struct {
	UserID             string
	Creator            bool // a creators row exists
	PayoutReady        bool
	PayoutReadyFirstAt *time.Time
	Held               bool   // an open hold, or user_status.banned
	OpenLineBatch      string // the batch of the creator's open line, "" when none
	OwedLAK            int64  // Owed(M) over every kind, before the migrated cash rule
	MigrationLAK       int64  // the migration rows inside OwedLAK
	ToPoints           bool   // intent 0046 returned migrated cash to points
	OldestUnpaid       *time.Time
	OwedSince          *time.Time // Lao date of the oldest row after the last payout, any kind
	DeletionFinal      bool
	ReleasedHoldID     string
}

// Owed is Owed(M) after the migrated cash rule (spec req. 2): from the deadline, a creator who was
// not payout-ready before it is not paid their migration rows, which belong to points (intent 0046),
// unless intent 0046 already returned them.
func (s Settings) Owed(f Facts, now time.Time) int64 {
	deadline := creator.Deadline(s.LaunchDay, s.Loc)
	if now.Before(deadline) || f.ToPoints || (f.PayoutReadyFirstAt != nil && f.PayoutReadyFirstAt.Before(deadline)) {
		return f.OwedLAK
	}
	return f.OwedLAK - f.MigrationLAK
}

// candidate is one creator being decided for one batch.
type candidate struct {
	f     Facts
	kind  string
	month time.Time
	owed  int64
	s     Settings
}

// carried: the oldest row since the last payout is in M − (CarryMonths − 1) or earlier.
func (c candidate) carried() bool {
	return c.f.OldestUnpaid != nil && !c.f.OldestUnpaid.After(c.month.AddDate(0, 1-c.s.CarryMonths, 0))
}

func (c candidate) belowMinimum() bool { return c.kind == KindMonthly && c.owed < c.s.MinimumLAK }

// rules leave a creator out; the first that applies gives the reason (spec req. 4). The account
// check (ReasonNoBankAccount) comes after them, in decide.
var rules = []struct {
	reason  string
	applies func(candidate) bool
}{
	{ReasonNotPayoutReady, func(c candidate) bool { return !c.f.Creator || !c.f.PayoutReady }},
	{ReasonHeld, func(c candidate) bool { return c.f.Held }},
	{ReasonOpenLine, func(c candidate) bool { return c.f.OpenLineBatch != "" }},
	{ReasonNothingOwed, func(c candidate) bool { return c.owed <= 0 }},
	{ReasonDeletedBelowMinimum, func(c candidate) bool { return c.f.DeletionFinal && c.owed < c.s.DeletionMinimumLAK }},
	// A final deletion at or above the deletion minimum is the last chance to pay.
	{ReasonBelowMinimum, func(c candidate) bool { return c.belowMinimum() && !c.carried() && !c.f.DeletionFinal }},
}

// gate is the first rule that leaves the creator out ("" when none) and Owed(M).
func (s Settings) gate(kind string, month time.Time, f Facts, now time.Time) (string, candidate) {
	c := candidate{f: f, kind: kind, month: month, owed: s.Owed(f, now), s: s}
	for _, r := range rules {
		if r.applies(c) {
			return r.reason, c
		}
	}
	return "", c
}

// Account is identity's verified payout account. Only Bank and the last 4 digits are stored.
type Account struct {
	Bank          string
	AccountName   string
	AccountNumber string
}

// last4 is the last 4 digits of the number, separators ("-", spaces) left out; "" when it has
// fewer than 4 digits.
func (a Account) last4() string {
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, a.AccountNumber)
	if len(digits) < 4 {
		return ""
	}
	return digits[len(digits)-4:]
}

// Decision is one creator's answer: a line, or the reason they are left out.
type Decision struct {
	Reason  string
	OwedLAK int64
	Line    *Line
}

// decide runs the rules, then the account check: acct is nil when identity has no verified account
// (or one whose number has fewer than 4 digits).
func (s Settings) decide(kind string, month time.Time, f Facts, acct *Account, now time.Time) Decision {
	reason, c := s.gate(kind, month, f, now)
	if reason == "" && (acct == nil || acct.last4() == "") {
		reason = ReasonNoBankAccount
	}
	if reason != "" {
		return Decision{Reason: reason, OwedLAK: c.owed}
	}
	l := &Line{UserID: f.UserID, GrossLAK: c.owed, NetLAK: c.owed, Bank: acct.Bank, AccountLast4: acct.last4(),
		PaidAnyway: c.belowMinimum() && c.carried(), Deletion: c.belowMinimum() && f.DeletionFinal,
		Late: kind == KindExtra, Status: LineOpen}
	if f.ReleasedHoldID != "" {
		l.ReleasedHoldID = new(f.ReleasedHoldID)
	}
	return Decision{OwedLAK: c.owed, Line: l}
}

// Batch is one creator_payout_batches row; Lines is filled on reads of one batch and on build.
type Batch struct {
	ID               string     `json:"id"`
	Kind             string     `json:"kind"`
	Month            string     `json:"period_month"`
	Status           string     `json:"status"`
	LineCount        int        `json:"line_count"`
	TotalLAK         int64      `json:"total_lak"`
	ApprovedTotalLAK *int64     `json:"approved_total_lak"`
	RequestedBy      string     `json:"requested_by"`
	RequestedAt      time.Time  `json:"requested_at"`
	DecidedBy        *string    `json:"decided_by"`
	DecidedAt        *time.Time `json:"decided_at"`
	DecisionReason   *string    `json:"decision_reason"`
	ClosedAt         *time.Time `json:"closed_at"`
	ExpiresAt        *time.Time `json:"expires_at"` // pending only
	Lines            []Line     `json:"lines,omitempty"`
	Exports          []Export   `json:"exports,omitempty"`
}

// header is the batch without its lines and exports (audit snapshots).
func (b Batch) header() Batch {
	b.Lines, b.Exports = nil, nil
	return b
}

func (b Batch) expiresAt() time.Time { return b.RequestedAt.Add(BatchTTL) }

// Line is one creator_payout_lines row.
type Line struct {
	BatchID        string     `json:"batch_id"`
	UserID         string     `json:"user_id"`
	GrossLAK       int64      `json:"gross_lak"`
	WithholdingLAK int64      `json:"withholding_lak"`
	NetLAK         int64      `json:"net_lak"`
	Bank           string     `json:"bank"`
	AccountLast4   string     `json:"account_last4"`
	PaidAnyway     bool       `json:"paid_anyway"`
	Deletion       bool       `json:"deletion"`
	Late           bool       `json:"late"`
	ReleasedHoldID *string    `json:"released_hold_id"`
	Status         string     `json:"status"`
	CancelCause    *string    `json:"cancel_cause"`
	ExportID       *string    `json:"export_id"`
	PayoutEntryID  *int64     `json:"payout_entry_id"`
	BankReference  *string    `json:"bank_reference"`
	FailedReason   *string    `json:"failed_reason"`
	ConfirmReason  *string    `json:"confirm_reason"`
	RecordedBy     *string    `json:"recorded_by"`
	RecordedAt     *time.Time `json:"recorded_at"`
}

// LeftOut is a creator the build leaves out, with the reason and what they are owed.
type LeftOut struct {
	UserID  string `json:"user_id"`
	Reason  string `json:"reason"`
	OwedLAK int64  `json:"owed_lak"`
}

// Candidates is what a build of kind for month would write now (GET …/payouts/candidates).
type Candidates struct {
	Month        string    `json:"period_month"`
	Kind         string    `json:"kind"`
	LineCount    int       `json:"line_count"`
	TotalLAK     int64     `json:"total_lak"`
	Lines        []Line    `json:"lines"`
	LeftOut      []LeftOut `json:"left_out"`
	OpenDisputes int       `json:"open_disputes"` // intent 0045, a warning only
}

func batchEntry(b Batch, actor, action, reason string, before *Batch, at time.Time) audit.Entry {
	e := audit.Entry{Actor: actor, Action: action, SubjectType: "payout_batch", SubjectID: b.ID, Reason: reason, After: b.header(), At: at}
	if before != nil {
		e.Before = before.header()
	}
	return e
}

func lineEntry(l Line, actor, action, reason string, before Line, at time.Time) audit.Entry {
	return audit.Entry{Actor: actor, Action: action, SubjectType: "payout_line", SubjectID: l.BatchID + ":" + l.UserID,
		Reason: reason, Before: before, After: l, At: at}
}

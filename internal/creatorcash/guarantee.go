package creatorcash

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
)

// The Founding Creator guarantee (intent 0044 Part 2). The values change only with a product
// decision that also changes the spec, so they are constants, not env.
const (
	// GuaranteeSwitchKey turns the guarantee on (seeded off by migration 00030).
	GuaranteeSwitchKey = "creator.guarantee"
	// GuaranteeLAK is what a guarantee month pays at least (HowItWorks:68).
	GuaranteeLAK int64 = 150_000
	// GuaranteePosts is the fewest eligible posts a month needs (RewardMechanism:248).
	GuaranteePosts = 8
	// GuaranteeMonths is how many full months of a founding window count (req. 4).
	GuaranteeMonths = 6
)

// Outcomes of a guarantee line (req. 6): the job writes one of the first five; only pending moves,
// once, to approved or excluded.
const (
	GuaranteeOff          = "guarantee_off"
	GuaranteeNotEligible  = "not_eligible"
	GuaranteeTooFewPosts  = "too_few_posts"
	GuaranteeEarnedEnough = "earned_enough"
	GuaranteePending      = "pending"
	GuaranteeApproved     = "approved"
	GuaranteeExcluded     = "excluded"
)

// GuaranteeOutcomes is the outcome vocabulary (00068's CHECK, db vocabulary test).
var GuaranteeOutcomes = []string{GuaranteeOff, GuaranteeNotEligible, GuaranteeTooFewPosts, GuaranteeEarnedEnough,
	GuaranteePending, GuaranteeApproved, GuaranteeExcluded}

// GuaranteeLine is one guarantee_lines row (the JSON shape is the audit snapshot). TopupLAK is
// GuaranteeLAK − EarnedLAK (> 0) when the outcome is pending, approved or excluded, else 0.
type GuaranteeLine struct {
	UserID       string     `json:"user_id"`
	Month        time.Time  `json:"period_month"`
	Posts        int64      `json:"posts"`
	EarnedLAK    int64      `json:"earned_lak"`
	GuaranteeLAK int64      `json:"guarantee_lak"`
	TopupLAK     int64      `json:"topup_lak"`
	Outcome      string     `json:"outcome"`
	EntryID      *int64     `json:"entry_id"`
	DecidedBy    string     `json:"decided_by,omitempty"`
	DecidedAt    *time.Time `json:"decided_at"`
	Reason       string     `json:"reason,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
}

// Founding is a creator's founding facts for a month, read from 0041's snapshots by the adapter
// with 0041's rule: the window of the snapshot in force on the month's last day (nil when it has
// none), and whether EligibleOn's basis was founding on every Lao day of the month.
type Founding struct {
	From, Until *time.Time
	EveryDay    bool
}

// GuaranteeFacts is what the job reads for one creator and month under the creators lock.
type GuaranteeFacts struct {
	SwitchOn  bool
	Founding  Founding
	Banned    bool
	Posts     int64
	EarnedLAK int64
}

// lastDay is the last Lao day of month (its first day).
func lastDay(month time.Time) time.Time { return month.AddDate(0, 1, -1) }

// GuaranteeMonthsOf is the first GuaranteeMonths full calendar months inside [from, until], both
// Lao dates (req. 4): a month counts only when the window covers its first and last day.
func GuaranteeMonthsOf(from, until time.Time) []time.Time {
	m := MonthOf(from)
	if !m.Equal(from) {
		m = m.AddDate(0, 1, 0)
	}
	var out []time.Time
	for len(out) < GuaranteeMonths && !lastDay(m).After(until) {
		out = append(out, m)
		m = m.AddDate(0, 1, 0)
	}
	return out
}

// IsGuaranteeMonth: month is one of the guarantee months of the window in force on its last day.
func (f Founding) IsGuaranteeMonth(month time.Time) bool {
	return f.From != nil && f.Until != nil && slices.ContainsFunc(GuaranteeMonthsOf(*f.From, *f.Until), month.Equal)
}

// DecideGuarantee is a guarantee month's line (req. 6): the first outcome that applies.
func DecideGuarantee(userID string, month time.Time, f GuaranteeFacts) GuaranteeLine {
	l := GuaranteeLine{UserID: userID, Month: month, Posts: f.Posts, EarnedLAK: f.EarnedLAK, GuaranteeLAK: GuaranteeLAK}
	switch {
	case !f.SwitchOn:
		l.Outcome = GuaranteeOff
	case f.Banned || !f.Founding.EveryDay:
		l.Outcome = GuaranteeNotEligible
	case f.Posts < GuaranteePosts:
		l.Outcome = GuaranteeTooFewPosts
	case f.EarnedLAK >= GuaranteeLAK:
		l.Outcome = GuaranteeEarnedEnough
	default:
		l.Outcome, l.TopupLAK = GuaranteePending, GuaranteeLAK-f.EarnedLAK
	}
	return l
}

// GuaranteeTx is one creator's transaction of cmd/guarantee; creatorcash/pgrepo implements it.
type GuaranteeTx interface {
	// LockCreator takes the creators row FOR UPDATE; false when the user has none.
	LockCreator(ctx context.Context, userID string) (bool, error)
	// Founding reads the creator's founding facts for month (0041's snapshots and rule).
	Founding(ctx context.Context, userID string, month time.Time) (Founding, error)
	UserBanned(ctx context.Context, userID string) (bool, error)
	// EligiblePosts counts the creator's posts of month with a counted day of quantity > 0 (req. 7).
	EligiblePosts(ctx context.Context, userID string, month time.Time) (int64, error)
	// Earned is F of the month's line plus the hold_release rows of its hold (req. 8).
	Earned(ctx context.Context, userID string, month time.Time) (int64, error)
	// InsertGuaranteeLine appends l; false when the creator already has the month's line.
	InsertGuaranteeLine(ctx context.Context, l GuaranteeLine) (bool, error)
}

// GuaranteeStore is the job's storage port.
type GuaranteeStore interface {
	MonthClosed(ctx context.Context, month time.Time) (bool, error)
	// FoundingCandidates is every user with a founding snapshot effective by upTo, in user_id byte
	// order (the creators lock order).
	FoundingCandidates(ctx context.Context, upTo time.Time) ([]string, error)
	InGuaranteeTx(ctx context.Context, fn func(GuaranteeTx) error) error
}

// Switches is the kill switch port (internal/killswitch/pgrepo implements it).
type Switches interface {
	Off(ctx context.Context, keys ...string) ([]string, error)
}

var (
	// ErrMonthNotClosed: cmd/creatorclose has not closed the month yet ("not yet", exit 1).
	ErrMonthNotClosed = errors.New("not yet: the creator cash month is not closed")
	// ErrBeforeLaunch: the month ends before CREATOR_LAUNCH_DAY.
	ErrBeforeLaunch = errors.New("the month ends before CREATOR_LAUNCH_DAY")
)

// GuaranteeRun is what the job logs: lines written per outcome, and lines an earlier run wrote.
type GuaranteeRun struct {
	Month    time.Time
	SwitchOn bool
	Written  map[string]int
	Existing int
}

// ComputeGuarantee writes month's guarantee lines (cmd/guarantee): refused before the close and for
// a month that ends before launchDay; then one transaction per candidate in user_id order, the
// creators row locked before anything is read. A re-run writes only the missing lines.
func ComputeGuarantee(ctx context.Context, st GuaranteeStore, sw Switches, month, launchDay, now time.Time) (GuaranteeRun, error) {
	month = MonthOf(month)
	last := lastDay(month)
	if last.Before(launchDay) {
		return GuaranteeRun{}, fmt.Errorf("%w: %s ends before %s", ErrBeforeLaunch, month.Format("2006-01"), launchDay.Format(time.DateOnly))
	}
	closed, err := st.MonthClosed(ctx, month)
	if err != nil {
		return GuaranteeRun{}, err
	}
	if !closed {
		return GuaranteeRun{}, fmt.Errorf("%w: %s (cmd/creatorclose)", ErrMonthNotClosed, month.Format("2006-01"))
	}
	off, err := sw.Off(ctx, GuaranteeSwitchKey)
	if err != nil {
		return GuaranteeRun{}, err
	}
	run := GuaranteeRun{Month: month, SwitchOn: len(off) == 0, Written: map[string]int{}}
	users, err := st.FoundingCandidates(ctx, last)
	if err != nil {
		return run, err
	}
	for _, u := range users {
		var outcome string
		var existed bool
		err := st.InGuaranteeTx(ctx, func(tx GuaranteeTx) error {
			outcome = ""
			if ok, err := tx.LockCreator(ctx, u); err != nil || !ok {
				return err
			}
			fd, err := tx.Founding(ctx, u, month)
			if err != nil || !fd.IsGuaranteeMonth(month) {
				return err
			}
			f := GuaranteeFacts{SwitchOn: run.SwitchOn, Founding: fd}
			if f.Banned, err = tx.UserBanned(ctx, u); err != nil {
				return err
			}
			if f.Posts, err = tx.EligiblePosts(ctx, u, month); err != nil {
				return err
			}
			if f.EarnedLAK, err = tx.Earned(ctx, u, month); err != nil {
				return err
			}
			l := DecideGuarantee(u, month, f)
			l.CreatedAt = now
			inserted, err := tx.InsertGuaranteeLine(ctx, l)
			outcome, existed = l.Outcome, !inserted
			return err
		})
		switch {
		case err != nil:
			return run, fmt.Errorf("creator %s: %w", u, err)
		case outcome == "":
		case existed:
			run.Existing++
		default:
			run.Written[outcome]++
		}
	}
	return run, nil
}

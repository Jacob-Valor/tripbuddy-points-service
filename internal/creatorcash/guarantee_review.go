package creatorcash

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/audit"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// The staff review of guarantee lines (intent 0044 req. 3, 9-12).
const (
	// GuaranteeMaxCreators caps approved lines per month and distinct creators ever (req. 9.6).
	GuaranteeMaxCreators = 10
	// GuaranteeMonthCapLAK caps the approved top-ups of one month (RewardMechanism:248).
	GuaranteeMonthCapLAK int64 = 1_500_000
	// GuaranteeReason is the guarantee_topup row's reason (req. 11).
	GuaranteeReason = "Founding Creator guarantee"
)

var (
	errGuaranteeNotFound    = apperr.New(apperr.NotFound, "NOT_FOUND", "guarantee line not found")
	errGuaranteeNotComputed = apperr.New(apperr.NotFound, "NOT_FOUND", "no guarantee lines for this month: cmd/guarantee has not run, or no Founding Creator had it as a guarantee month")
	errGuaranteeDecided     = apperr.New(apperr.Conflict, "GUARANTEE_LINE_DECIDED", "this guarantee line is already decided")
	errGuaranteeSelf        = apperr.New(apperr.Forbidden, "SELF_ADJUSTMENT", "nobody may decide their own guarantee line")
	errGuaranteeOff         = apperr.New(apperr.Conflict, "GUARANTEE_OFF", "the Founding Creator guarantee is switched off (kill switch creator.guarantee)")
)

// GuaranteeTopupKey is the guarantee_topup row's idempotency key, also its approval_id (req. 11).
func GuaranteeTopupKey(userID string, month time.Time) string {
	return KindGuaranteeTopup + ":" + userID + ":" + month.Format("2006-01")
}

// Decider is the staff member deciding a line: the token's sub and app_sub (empty when none).
type Decider struct {
	Subject string
	AppUser string
}

func (d Decider) owns(userID string) bool {
	return d.Subject == userID || (d.AppUser != "" && d.AppUser == userID)
}

// GuaranteeCounts are the approved lines the limits count (req. 9.6), read under the guarantee lock.
type GuaranteeCounts struct {
	MonthLines   int   // approved lines of the month
	MonthLAK     int64 // their top-ups
	CreatorLines int   // the creator's approved lines, every month
	Creators     int   // distinct creators with an approved line, every month
}

// Allows refuses an approval of topup that would pass a limit. A creator with an approved line is
// already one of the distinct creators.
func (c GuaranteeCounts) Allows(topup int64) error {
	var over []string
	if c.MonthLines+1 > GuaranteeMaxCreators {
		over = append(over, fmt.Sprintf("%d approved lines in the month", GuaranteeMaxCreators))
	}
	if c.MonthLAK+topup > GuaranteeMonthCapLAK {
		over = append(over, fmt.Sprintf("%d LAK approved in the month", GuaranteeMonthCapLAK))
	}
	if c.CreatorLines+1 > GuaranteeMonths {
		over = append(over, fmt.Sprintf("%d approved top-ups for this creator", GuaranteeMonths))
	}
	if c.CreatorLines == 0 && c.Creators+1 > GuaranteeMaxCreators {
		over = append(over, fmt.Sprintf("%d creators with an approved top-up", GuaranteeMaxCreators))
	}
	if len(over) == 0 {
		return nil
	}
	return apperr.New(apperr.Conflict, "GUARANTEE_LIMIT", "approving would pass the limit of "+strings.Join(over, " and "))
}

// GuaranteeTotals of a month's lines (req. 12).
type GuaranteeTotals struct {
	ApprovedCount int
	ApprovedLAK   int64
	PendingCount  int
	PendingLAK    int64
}

func totalsOf(lines []GuaranteeLine) GuaranteeTotals {
	var t GuaranteeTotals
	for _, l := range lines {
		switch l.Outcome {
		case GuaranteeApproved:
			t.ApprovedCount++
			t.ApprovedLAK += l.TopupLAK
		case GuaranteePending:
			t.PendingCount++
			t.PendingLAK += l.TopupLAK
		}
	}
	return t
}

// GuaranteeMonth is the review page of one month (req. 12).
type GuaranteeMonth struct {
	Month    time.Time
	SwitchOn bool
	Lines    []GuaranteeLine
	Totals   GuaranteeTotals
}

// GuaranteeWindow is a creator's founding window in their highest stored snapshot (nil dates when
// that snapshot has none).
type GuaranteeWindow struct {
	UserID      string
	From, Until *time.Time
}

// GuaranteeCreator is one row of the summary (req. 3): the guarantee months of the latest window
// and any month with a line, each with its line (nil before the line exists).
type GuaranteeCreator struct {
	GuaranteeWindow
	GuaranteeMonths []time.Time
	Months          []GuaranteeMonthLine
	ApprovedCount   int
}

type GuaranteeMonthLine struct {
	Month time.Time
	Line  *GuaranteeLine
}

// GuaranteeSummary is req. 3 with the totals over the guarantee's whole life.
type GuaranteeSummary struct {
	Creators         []GuaranteeCreator
	ApprovedCreators int
	ApprovedLAK      int64
}

// Summarize joins the windows (one per creator, in the order given) with every line.
func Summarize(windows []GuaranteeWindow, lines []GuaranteeLine) GuaranteeSummary {
	byUser := map[string][]GuaranteeLine{}
	for _, l := range lines {
		byUser[l.UserID] = append(byUser[l.UserID], l)
	}
	out := GuaranteeSummary{Creators: make([]GuaranteeCreator, 0, len(windows))}
	for _, w := range windows {
		c := GuaranteeCreator{GuaranteeWindow: w, GuaranteeMonths: []time.Time{}}
		if w.From != nil && w.Until != nil {
			c.GuaranteeMonths = GuaranteeMonthsOf(*w.From, *w.Until)
		}
		months := slices.Clone(c.GuaranteeMonths)
		for _, l := range byUser[w.UserID] {
			if !slices.ContainsFunc(months, l.Month.Equal) {
				months = append(months, l.Month)
			}
		}
		slices.SortFunc(months, func(a, b time.Time) int { return a.Compare(b) })
		for _, m := range months {
			ml := GuaranteeMonthLine{Month: m}
			if i := slices.IndexFunc(byUser[w.UserID], func(l GuaranteeLine) bool { return l.Month.Equal(m) }); i >= 0 {
				ml.Line = &byUser[w.UserID][i]
				if ml.Line.Outcome == GuaranteeApproved {
					c.ApprovedCount++
					out.ApprovedLAK += ml.Line.TopupLAK
				}
			}
			c.Months = append(c.Months, ml)
		}
		if c.ApprovedCount > 0 {
			out.ApprovedCreators++
		}
		out.Creators = append(out.Creators, c)
	}
	return out
}

// GuaranteeReviewTx is one approve or exclude transaction; creatorcash/pgrepo implements it. Lock
// order (req. 9): the creators row, the guarantee advisory lock (approve only), then the line.
type GuaranteeReviewTx interface {
	LockCreator(ctx context.Context, userID string) (bool, error)
	LockGuarantee(ctx context.Context) error
	LockGuaranteeLine(ctx context.Context, userID string, month time.Time) (GuaranteeLine, bool, error)
	ApprovedCounts(ctx context.Context, userID string, month time.Time) (GuaranteeCounts, error)
	// InsertGuaranteeTopup appends the line's guarantee_topup row and returns its id.
	InsertGuaranteeTopup(ctx context.Context, l GuaranteeLine, by string, at time.Time) (int64, error)
	// DecideGuaranteeLine stores l's outcome and decision columns.
	DecideGuaranteeLine(ctx context.Context, l GuaranteeLine) error
	Audit(ctx context.Context, e audit.Entry) error
}

// GuaranteeReviewRepo is the review's storage port.
type GuaranteeReviewRepo interface {
	InReviewTx(ctx context.Context, fn func(GuaranteeReviewTx) error) error
	MonthLines(ctx context.Context, month time.Time) ([]GuaranteeLine, error)
	// Windows is every creator whose highest snapshot has a founding window or who has a line, in
	// user_id order; Lines every line.
	Windows(ctx context.Context) ([]GuaranteeWindow, error)
	Lines(ctx context.Context) ([]GuaranteeLine, error)
}

// GuaranteeReview serves the staff routes.
type GuaranteeReview struct {
	repo     GuaranteeReviewRepo
	switches Switches
	now      func() time.Time
}

func NewGuaranteeReview(repo GuaranteeReviewRepo, sw Switches, now func() time.Time) *GuaranteeReview {
	if now == nil {
		now = time.Now
	}
	return &GuaranteeReview{repo: repo, switches: sw, now: now}
}

func (r *GuaranteeReview) switchOn(ctx context.Context) (bool, error) {
	off, err := r.switches.Off(ctx, GuaranteeSwitchKey)
	return len(off) == 0, err
}

// Month is req. 12; NOT_FOUND when the month has no line.
func (r *GuaranteeReview) Month(ctx context.Context, month time.Time) (GuaranteeMonth, error) {
	lines, err := r.repo.MonthLines(ctx, month)
	if err != nil {
		return GuaranteeMonth{}, err
	}
	if len(lines) == 0 {
		return GuaranteeMonth{}, errGuaranteeNotComputed
	}
	on, err := r.switchOn(ctx)
	return GuaranteeMonth{Month: month, SwitchOn: on, Lines: lines, Totals: totalsOf(lines)}, err
}

// Creators is req. 3.
func (r *GuaranteeReview) Creators(ctx context.Context) (GuaranteeSummary, error) {
	windows, err := r.repo.Windows(ctx)
	if err != nil {
		return GuaranteeSummary{}, err
	}
	lines, err := r.repo.Lines(ctx)
	return Summarize(windows, lines), err
}

// Approve is req. 9: the line moves to approved with its guarantee_topup row and audit row, in one
// transaction. Refusals in order: not found, decided, the caller's own line, switch off, a limit.
func (r *GuaranteeReview) Approve(ctx context.Context, month time.Time, userID string, by Decider) (GuaranteeLine, error) {
	on, err := r.switchOn(ctx)
	if err != nil {
		return GuaranteeLine{}, err
	}
	now := r.now().UTC()
	var out GuaranteeLine
	err = r.repo.InReviewTx(ctx, func(tx GuaranteeReviewTx) error {
		l, err := lockPending(ctx, tx, month, userID, by, tx.LockGuarantee)
		if err != nil {
			return err
		}
		if !on {
			return errGuaranteeOff
		}
		counts, err := tx.ApprovedCounts(ctx, userID, month)
		if err != nil {
			return err
		}
		if err := counts.Allows(l.TopupLAK); err != nil {
			return err
		}
		before := l
		id, err := tx.InsertGuaranteeTopup(ctx, l, by.Subject, now)
		if err != nil {
			return err
		}
		l.Outcome, l.EntryID, l.DecidedBy, l.DecidedAt = GuaranteeApproved, &id, by.Subject, &now
		if err := tx.DecideGuaranteeLine(ctx, l); err != nil {
			return err
		}
		out = l
		return tx.Audit(ctx, lineEntry(l, by.Subject, "guarantee.approved", fmt.Sprintf("top-up of %d LAK approved", l.TopupLAK), before, now))
	})
	return out, err
}

// Exclude is req. 10: a pending line becomes excluded with the reason; nothing is owed.
func (r *GuaranteeReview) Exclude(ctx context.Context, month time.Time, userID string, by Decider, reason string) (GuaranteeLine, error) {
	if err := audit.ValidReason(reason); err != nil {
		return GuaranteeLine{}, err
	}
	reason = strings.TrimSpace(reason)
	now := r.now().UTC()
	var out GuaranteeLine
	err := r.repo.InReviewTx(ctx, func(tx GuaranteeReviewTx) error {
		l, err := lockPending(ctx, tx, month, userID, by, nil)
		if err != nil {
			return err
		}
		before := l
		l.Outcome, l.DecidedBy, l.DecidedAt, l.Reason = GuaranteeExcluded, by.Subject, &now, reason
		if err := tx.DecideGuaranteeLine(ctx, l); err != nil {
			return err
		}
		out = l
		return tx.Audit(ctx, lineEntry(l, by.Subject, "guarantee.excluded", reason, before, now))
	})
	return out, err
}

// lockPending takes the creators row, then lock (the approval's advisory lock) when set, then the
// line, and refuses a missing, decided or own line.
func lockPending(ctx context.Context, tx GuaranteeReviewTx, month time.Time, userID string, by Decider, lock func(context.Context) error) (GuaranteeLine, error) {
	ok, err := tx.LockCreator(ctx, userID)
	if err != nil {
		return GuaranteeLine{}, err
	}
	if !ok {
		return GuaranteeLine{}, errGuaranteeNotFound
	}
	if lock != nil {
		if err := lock(ctx); err != nil {
			return GuaranteeLine{}, err
		}
	}
	l, ok, err := tx.LockGuaranteeLine(ctx, userID, month)
	switch {
	case err != nil:
		return GuaranteeLine{}, err
	case !ok:
		return GuaranteeLine{}, errGuaranteeNotFound
	case l.Outcome != GuaranteePending:
		return GuaranteeLine{}, errGuaranteeDecided
	case by.owns(userID):
		return GuaranteeLine{}, errGuaranteeSelf
	}
	return l, nil
}

func lineEntry(l GuaranteeLine, actor, action, reason string, before GuaranteeLine, at time.Time) audit.Entry {
	return audit.Entry{Actor: actor, Action: action, SubjectType: "guarantee_line", SubjectID: l.UserID + ":" + l.Month.Format("2006-01"),
		Reason: reason, Before: before, After: l, At: at}
}

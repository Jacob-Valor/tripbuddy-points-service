package ledger

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
)

// Migrated creator cash returned to points (intent 0046, Business §6.3): the opening creator cash
// of the old wallet migration goes back to the wallet, once, at 10 LAK a point rounded up, when
// the user was not payout-ready before the deadline (creator.Deadline, computed by the caller). A
// one-off run (cmd/return-migrated-cash).
const (
	SourceMigratedCash = "migrated_cash"
	// ReasonMigratedCash is the entry's reason code; History shows "Old creator cash returned as points".
	ReasonMigratedCash = "migrated_cash_points"
	// ToPointsReason is creator_earnings.reason of the to_points row (its CHECK needs one).
	ToPointsReason = "Migrated creator cash not claimed in time, returned as points"
	// ReturnWait is the event window of docs/events.md §4: from deadline + ReturnWait every
	// creator.eligibility_changed that occurred before the deadline has arrived or been refused.
	ReturnWait = 7 * 24 * time.Hour
)

// Skip reasons of DecideReturn.
const (
	SkipReturned    = "already_returned"
	SkipQualified   = "qualified_in_time"
	SkipBanned      = "banned"
	SkipDeleted     = "deleted"
	SkipHeld        = "held"
	SkipOpenLine    = "open_payout_line"
	SkipNothingOwed = "nothing_owed"
)

// ReturnFacts is what decides one user's return (spec req. 3, 5, 6).
type ReturnFacts struct {
	UserID             string
	MigrationLAK       int64 // the migration row
	BalanceLAK         int64 // the sum of all the user's creator_earnings rows
	PayoutReadyFirstAt *time.Time
	Returned           bool // a to_points row exists
	Banned             bool
	Deleting           bool // account deletion pending (intent 0053), inside or after the grace
	Held               bool // an open creator payout hold (intent 0043)
	OpenLine           bool // an open creator payout line (intent 0043)
}

// returnSkips is the skip rule, checked in order; a user matching none is due.
var returnSkips = []struct {
	reason  string
	applies func(f ReturnFacts, deadline time.Time) bool
}{
	{SkipReturned, func(f ReturnFacts, _ time.Time) bool { return f.Returned }},
	{SkipQualified, func(f ReturnFacts, d time.Time) bool {
		return f.PayoutReadyFirstAt != nil && f.PayoutReadyFirstAt.Before(d)
	}},
	{SkipBanned, func(f ReturnFacts, _ time.Time) bool { return f.Banned }},
	{SkipDeleted, func(f ReturnFacts, _ time.Time) bool { return f.Deleting }},
	{SkipHeld, func(f ReturnFacts, _ time.Time) bool { return f.Held }},
	{SkipOpenLine, func(f ReturnFacts, _ time.Time) bool { return f.OpenLine }},
	{SkipNothingOwed, func(f ReturnFacts, _ time.Time) bool {
		lak, _ := PlanReturn(f.MigrationLAK, f.BalanceLAK)
		return lak == 0
	}},
}

// ReturnSkips are the skip reasons in the order DecideReturn checks them.
var ReturnSkips = func() []string {
	out := make([]string, len(returnSkips))
	for i, s := range returnSkips {
		out[i] = s.reason
	}
	return out
}()

// CashReturn is one due user's return.
type CashReturn struct {
	UserID       string
	MigrationLAK int64
	BalanceLAK   int64
	ReturnedLAK  int64
	Points       int64
}

// RoundingLAK is what rounding up adds, 0 to 9 LAK.
func (c CashReturn) RoundingLAK() int64 { return c.Points*PointLAK - c.ReturnedLAK }

// PlanReturn is spec req. 6: min(migration, balance) LAK, never below 0, as points rounded up.
func PlanReturn(migrationLAK, balanceLAK int64) (returnedLAK, points int64) {
	returnedLAK = max(0, min(migrationLAK, balanceLAK))
	points = returnedLAK / PointLAK
	if returnedLAK%PointLAK != 0 {
		points++
	}
	return returnedLAK, points
}

// DecideReturn returns the user's return, or the first skip reason that applies.
func DecideReturn(f ReturnFacts, deadline time.Time) (CashReturn, string, error) {
	for _, s := range returnSkips {
		if s.applies(f, deadline) {
			return CashReturn{}, s.reason, nil
		}
	}
	lak, points := PlanReturn(f.MigrationLAK, f.BalanceLAK)
	if points > maxEntryAmount {
		return CashReturn{}, "", fmt.Errorf("%d points do not fit a ledger amount (max %d)", points, maxEntryAmount)
	}
	return CashReturn{UserID: f.UserID, MigrationLAK: f.MigrationLAK, BalanceLAK: f.BalanceLAK, ReturnedLAK: lak, Points: points}, "", nil
}

// MigratedCashRuleKey is the entry's rule_key (Spec B.1).
func MigratedCashRuleKey(userID string) string {
	return fmt.Sprintf("%s:%s:%s:%s:1", SourceMigratedCash, userID, TypeEarn, userID)
}

// CashReturnRecord is the migrated_cash_returns row written with the to_points row and the entry.
type CashReturnRecord struct {
	CashReturn
	LaunchDay        time.Time
	Deadline         time.Time
	CreatorEarningID int64
	EntryID          int64
	ReturnedAt       time.Time
}

// CashReturnState is a record, a to_points row or a migrated_cash entry with what the database now
// holds for the user.
type CashReturnState struct {
	UserID       string
	Recorded     bool
	Record       CashReturn // MigrationLAK, ReturnedLAK and Points as recorded
	MigrationLAK int64      // the migration rows
	ReturnedLAK  int64      // minus the to_points rows
	Points       int64      // the migrated_cash entries
}

// problem is "" when the record, its to_points row, its entry and the migration row agree.
func (s CashReturnState) problem() string {
	switch {
	case !s.Recorded:
		return "to_points row or migrated_cash entry without a record"
	case s.MigrationLAK != s.Record.MigrationLAK || s.ReturnedLAK != s.Record.ReturnedLAK || s.Points != s.Record.Points:
		return fmt.Sprintf("record migration %d / returned %d LAK / %d points, database %d / %d LAK / %d points",
			s.Record.MigrationLAK, s.Record.ReturnedLAK, s.Record.Points, s.MigrationLAK, s.ReturnedLAK, s.Points)
	}
	return ""
}

// ReturnRepo is the storage port of the return; internal/ledger/pgrepo implements it.
type ReturnRepo interface {
	Repo
	// MigratedCash reads the facts of every user with a migration row, by user_id. One statement, no lock.
	MigratedCash(ctx context.Context) ([]ReturnFacts, error)
	InReturnTx(ctx context.Context, fn func(ReturnTx) error) error
	// CashReturnStates reads every record, to_points row and migrated_cash entry. One statement.
	CashReturnStates(ctx context.Context) ([]CashReturnState, error)
}

// ReturnTx is one user's return transaction.
type ReturnTx interface {
	Tx
	CreatorLock
	// MigratedCashOf reads the user's facts; zero facts when the user has no migration row.
	MigratedCashOf(ctx context.Context, userID string) (ReturnFacts, error)
	// InsertToPoints returns false when the user's to_points row already exists.
	InsertToPoints(ctx context.Context, userID string, returnedLAK int64, at time.Time) (id int64, inserted bool, err error)
	InsertCashReturn(ctx context.Context, r CashReturnRecord) error
}

// CreatorLock is intent 0041's creators row lock; cmd/return-migrated-cash wires
// internal/creator/pgrepo (ledger/pgrepo calls the factory with its transaction), so the ledger
// imports no creator code.
type CreatorLock interface {
	// EnsureLocked inserts the user's creators row when missing, then locks it (FOR UPDATE): the
	// lock the payout builder, ban holds and creator cash approvals take first too.
	EnsureLocked(ctx context.Context, userID string, now time.Time) error
}

// ReturnOptions are the run's settings (config.ReturnMigratedCash).
type ReturnOptions struct {
	LaunchDay time.Time // CREATOR_LAUNCH_DAY
	Deadline  time.Time // creator.Deadline of LaunchDay
	Apply     bool      // false = dry run
}

// ReturnMismatch is a user whose record disagrees with the database.
type ReturnMismatch struct {
	UserID  string
	Problem string
}

// ReturnRun is the run's summary for ops and finance.
type ReturnRun struct {
	Deadline   time.Time
	ApplyFrom  time.Time
	Due        []CashReturn // dry run: due now; applied: returned by this run
	Skipped    map[string]int
	Mismatches []ReturnMismatch
}

// Totals are the returned LAK, the points and the rounding of Due.
func (r ReturnRun) Totals() (returnedLAK, points, roundingLAK int64) {
	for _, c := range r.Due {
		returnedLAK += c.ReturnedLAK
		points += c.Points
		roundingLAK += c.RoundingLAK()
	}
	return returnedLAK, points, roundingLAK
}

var (
	// ErrReturnTooEarly: an applied run before deadline + ReturnWait.
	ErrReturnTooEarly = errors.New("migrated cash return: too early to apply")
	// ErrReturnMismatch: a record disagrees with its rows (a money bug).
	ErrReturnMismatch = errors.New("migrated cash return: records disagree with the database")
)

// Returner runs the return (cmd/return-migrated-cash).
type Returner struct {
	repo ReturnRepo
	svc  *Service
	now  func() time.Time
}

func NewReturner(repo ReturnRepo, now func() time.Time) *Returner {
	if now == nil {
		now = time.Now
	}
	return &Returner{repo: repo, svc: NewService(repo, nil, earn.Settings{}, now), now: now}
}

// Run decides every user with migrated cash and, with o.Apply, returns each due one in its own
// transaction, then checks every record. It stops at the first write error.
func (r *Returner) Run(ctx context.Context, o ReturnOptions) (ReturnRun, error) {
	run := ReturnRun{Deadline: o.Deadline, ApplyFrom: o.Deadline.Add(ReturnWait), Skipped: map[string]int{}}
	if o.Apply && r.now().Before(run.ApplyFrom) {
		return run, fmt.Errorf("%w: applies from %s", ErrReturnTooEarly, run.ApplyFrom.UTC().Format(time.RFC3339))
	}
	facts, err := r.repo.MigratedCash(ctx)
	if err != nil {
		return run, err
	}
	for _, f := range facts {
		c, skip, err := DecideReturn(f, o.Deadline)
		if err == nil && skip == "" && o.Apply {
			c, skip, err = r.returnOne(ctx, f.UserID, o)
		}
		if err != nil {
			return run, fmt.Errorf("user %s: %w", f.UserID, err)
		}
		if skip != "" {
			run.Skipped[skip]++
			continue
		}
		run.Due = append(run.Due, c)
	}
	states, err := r.repo.CashReturnStates(ctx)
	if err != nil {
		return run, err
	}
	for _, s := range states {
		if p := s.problem(); p != "" {
			run.Mismatches = append(run.Mismatches, ReturnMismatch{UserID: s.UserID, Problem: p})
		}
	}
	if len(run.Mismatches) > 0 {
		return run, fmt.Errorf("%w: %d users", ErrReturnMismatch, len(run.Mismatches))
	}
	return run, nil
}

// returnOne decides the user again under the creators lock (spec req. 9) and writes the to_points
// row, the entry (wallet lock, wallet update and shadow in PostEntry) and the record.
func (r *Returner) returnOne(ctx context.Context, userID string, o ReturnOptions) (CashReturn, string, error) {
	var (
		c    CashReturn
		skip string
	)
	err := r.repo.InReturnTx(ctx, func(tx ReturnTx) error {
		if err := tx.EnsureLocked(ctx, userID, r.now().UTC()); err != nil {
			return err
		}
		f, err := tx.MigratedCashOf(ctx, userID)
		if err != nil {
			return err
		}
		if c, skip, err = DecideReturn(f, o.Deadline); err != nil || skip != "" {
			return err
		}
		now := r.now().UTC()
		id, inserted, err := tx.InsertToPoints(ctx, userID, c.ReturnedLAK, now)
		if err != nil {
			return err
		}
		if !inserted { // read as absent under the same lock: kept as the database's word
			return fmt.Errorf("to_points:%s already exists", userID)
		}
		key := MigratedCashRuleKey(userID)
		p, err := r.svc.PostEntry(ctx, tx, NewEntry{
			UserID: userID, Type: TypeEarn, Category: CategoryAdmin, Amount: int(c.Points), RuleKey: key,
			FundedBy: FundedTripbuddy, Reason: ReasonMigratedCash, SourceType: SourceMigratedCash, SourceID: userID,
		})
		if err != nil {
			return err
		}
		if p.Duplicate {
			return fmt.Errorf("entry %s already exists without a to_points row", key)
		}
		return tx.InsertCashReturn(ctx, CashReturnRecord{CashReturn: c, LaunchDay: o.LaunchDay, Deadline: o.Deadline,
			CreatorEarningID: id, EntryID: p.Entry.ID, ReturnedAt: now})
	})
	return c, skip, err
}

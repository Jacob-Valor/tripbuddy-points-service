package ledger

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
)

// Old wallet migration (Spec B.0, intent 0025): each backend wallet becomes one earn entry worth the
// same LAK at the new point value, and its creator points become opening creator cash.
const (
	SourceMigration = "migration"
	// ReasonMigration is the entry's fixed reason code; History shows "Points converted to the new
	// Buddy Point value" for it.
	ReasonMigration = "migration_x10"
	// MigrationBy is creator_earnings.created_by of the opening creator rows.
	MigrationBy = "migration"
	// CreatorMigrationReason is creator_earnings.reason of those rows (its CHECK needs one).
	CreatorMigrationReason = "Old creator points (SCAN_CREATOR_SHARE, GO_WITH_BONUS) converted to cash"

	OldPointLAK = 100 // one backend point
	PointLAK    = 10  // one Buddy Point
	// MaxOldPoints bounds the old balance and creator points (a backend integer); it also keeps every
	// × 100 LAK product far inside int64.
	MaxOldPoints = math.MaxInt32

	pointsPerOldPoint = OldPointLAK / PointLAK
	maxEntryAmount    = math.MaxInt32 // point_entries.amount is an integer column
)

// OldWallet is one row of the backend export (ops/wallet-migration.md).
type OldWallet struct {
	UserID        string
	OldBalance    int64 // backend points (100 LAK each)
	CreatorPoints int64 // backend points from SCAN_CREATOR_SHARE and GO_WITH_BONUS
	CreatorLAK    int64 // the recorded lak_value of those points
}

// WalletMigration is what one old wallet becomes (Spec B.0 steps 2-3).
type WalletMigration struct {
	OldWallet
	NewPoints         int64 // the earn entry; 0 = no entry (an amount is never 0)
	Shortfall         int64 // creator points already gone from the old balance, in old points
	CreatorLAKCarried int64 // the opening creator_earnings row; 0 = no row
}

// MigrationRuleKey is the entry's rule_key (Spec B.0 step 2).
func MigrationRuleKey(userID string) string {
	return fmt.Sprintf("%s:%s:%s:%s:1", SourceMigration, userID, TypeEarn, userID)
}

// PlanMigration computes one user's migration, or refuses inputs out of range.
func PlanMigration(w OldWallet) (WalletMigration, error) {
	switch {
	case w.UserID == "" || len(w.UserID) > MaxIDLen:
		return WalletMigration{}, fmt.Errorf("user_id must be 1-%d bytes", MaxIDLen)
	case w.OldBalance < 0 || w.CreatorPoints < 0 || w.CreatorLAK < 0:
		return WalletMigration{}, errors.New("old_balance, creator_points and creator_lak must be >= 0")
	case w.OldBalance > MaxOldPoints || w.CreatorPoints > MaxOldPoints:
		return WalletMigration{}, fmt.Errorf("old_balance and creator_points must be <= %d", MaxOldPoints)
	}
	m := WalletMigration{OldWallet: w}
	if kept := w.OldBalance - w.CreatorPoints; kept >= 0 {
		if kept > maxEntryAmount/pointsPerOldPoint {
			return WalletMigration{}, fmt.Errorf("%d new points do not fit a ledger amount (max %d)", kept*pointsPerOldPoint, maxEntryAmount)
		}
		m.NewPoints = kept * pointsPerOldPoint
	} else {
		m.Shortfall = -kept
	}
	m.CreatorLAKCarried = max(0, w.CreatorLAK-m.Shortfall*OldPointLAK)
	return m, nil
}

// CheckMigration is Spec B.0 step 4 for one user: newPoints is what the ledger holds (or will hold),
// creatorLAK the sum of the opening creator rows, shortfall the recorded one. Callers pass inputs
// within PlanMigration's bounds. nil when (a), (b) and (c) hold.
func CheckMigration(w OldWallet, newPoints, creatorLAK, shortfall int64) error {
	var errs []error
	if newPoints != max(0, (w.OldBalance-w.CreatorPoints)*pointsPerOldPoint) || shortfall != max(0, w.CreatorPoints-w.OldBalance) {
		errs = append(errs, fmt.Errorf("(a) new points %d with shortfall %d, want (old balance %d - creator points %d) x %d or 0 with the shortfall",
			newPoints, shortfall, w.OldBalance, w.CreatorPoints, pointsPerOldPoint))
	}
	if want := max(0, w.CreatorLAK-shortfall*OldPointLAK); creatorLAK != want {
		errs = append(errs, fmt.Errorf("(b) creator rows %d LAK, want %d", creatorLAK, want))
	}
	if w.OldBalance*OldPointLAK != newPoints*PointLAK+OldPointLAK*w.CreatorPoints-OldPointLAK*shortfall {
		errs = append(errs, fmt.Errorf("(c) old balance x %d LAK != new points x %d LAK + creator points x %d LAK - shortfall x %d LAK",
			OldPointLAK, PointLAK, OldPointLAK, OldPointLAK))
	}
	return errors.Join(errs...)
}

// MigrationTotals is the run summary for ops and finance (Spec B.0 step 4).
type MigrationTotals struct {
	Users             int
	OldPoints         int64
	NewPoints         int64
	CreatorPoints     int64
	CreatorLAK        int64 // recorded lak_value of the creator points
	CreatorLAKCarried int64 // opening creator cash written
	ShortfallUsers    int
	Shortfall         int64 // old points
	// Users whose creator LAK was used up by the shortfall (no creator row), and that LAK.
	NoCreatorRowUsers    int
	CreatorLAKNotCarried int64
	// Finance: lak_value - 100 LAK × creator points, total and how many users differ.
	LAKDifferenceUsers int
	LAKDifference      int64
}

var errTotalOverflow = errors.New("totals overflow int64")

// SumMigrations adds up a planned file; it refuses totals that would overflow.
func SumMigrations(ms []WalletMigration) (MigrationTotals, error) {
	var t MigrationTotals
	ok := true
	add := func(dst *int64, v int64) {
		if (v > 0 && *dst > math.MaxInt64-v) || (v < 0 && *dst < math.MinInt64-v) {
			ok = false
			return
		}
		*dst += v
	}
	for _, m := range ms {
		t.Users++
		add(&t.OldPoints, m.OldBalance)
		add(&t.NewPoints, m.NewPoints)
		add(&t.CreatorPoints, m.CreatorPoints)
		add(&t.CreatorLAK, m.CreatorLAK)
		add(&t.CreatorLAKCarried, m.CreatorLAKCarried)
		add(&t.CreatorLAKNotCarried, m.CreatorLAK-m.CreatorLAKCarried)
		if m.Shortfall > 0 {
			t.ShortfallUsers++
			add(&t.Shortfall, m.Shortfall)
		}
		if m.CreatorLAK > 0 && m.CreatorLAKCarried == 0 {
			t.NoCreatorRowUsers++
		}
		if d := m.CreatorLAK - m.CreatorPoints*OldPointLAK; d != 0 {
			t.LAKDifferenceUsers++
			add(&t.LAKDifference, d)
		}
	}
	if !ok {
		return MigrationTotals{}, errTotalOverflow
	}
	return t, nil
}

// MigrationRepo is the storage port of the wallet migration; internal/ledger/pgrepo implements it.
type MigrationRepo interface {
	// InMigrationTx runs fn in one database transaction; fn's error rolls it back.
	InMigrationTx(ctx context.Context, fn func(tx MigrationTx) error) error
	// WalletMigrations reads every stored migration with what the ledger and creator_earnings hold.
	WalletMigrations(ctx context.Context) ([]MigrationState, error)
}

// MigrationTx is one user's migration transaction: the wallet and entry writes of AdjustmentTx plus
// the creator row and the record.
type MigrationTx interface {
	AdjustmentTx
	// WalletMigrationInputs returns the file values the user was migrated with; ok is false when
	// the user has no record.
	WalletMigrationInputs(ctx context.Context, userID string) (w OldWallet, ok bool, err error)
	// InsertMigrationCreatorEarning returns false when the user's opening creator row already exists.
	InsertMigrationCreatorEarning(ctx context.Context, userID string, amountLAK int64, at time.Time) (id int64, inserted bool, err error)
	// InsertWalletMigration returns false when the user already has a record.
	InsertWalletMigration(ctx context.Context, r MigrationRecord) (bool, error)
}

// MigrationRecord is the wallet_migrations row written with the user's entry and creator row.
type MigrationRecord struct {
	WalletMigration
	EntryID          int64 // 0 when NewPoints is 0
	CreatorEarningID int64 // 0 when CreatorLAKCarried is 0
	MigratedAt       time.Time
}

// MigrationState is a stored record's inputs and shortfall with what the database now holds for
// the user: the sum of migration entries and of opening creator rows.
type MigrationState struct {
	OldWallet
	Shortfall      int64
	LedgerPoints   int64
	CreatorRowsLAK int64
}

// ErrMigrationMismatch: the user was already migrated from other file values.
var ErrMigrationMismatch = errors.New("already migrated with other values")

// errAlreadyMigrated rolls back a transaction that found the user migrated by another run.
var errAlreadyMigrated = errors.New("already migrated")

// Migrator writes and checks the wallet migration (cmd/import-wallets).
type Migrator struct {
	repo MigrationRepo
	now  func() time.Time
}

func NewMigrator(repo MigrationRepo, now func() time.Time) *Migrator {
	if now == nil {
		now = time.Now
	}
	return &Migrator{repo: repo, now: now}
}

// MigrationFailure is one user that fails Spec B.0 step 4 or cannot be migrated from this file.
type MigrationFailure struct {
	UserID  string
	Problem string
}

// MigrationCheck compares a planned file with the database.
type MigrationCheck struct {
	Pending  []WalletMigration // in the file, not migrated yet
	Done     int               // migrated with the same values, and the database passes the checks
	Failures []MigrationFailure
}

func (c MigrationCheck) OK() bool { return len(c.Failures) == 0 }

// Check runs Spec B.0 step 4 on every planned user (computed values) and on every stored one (what
// the ledger and creator_earnings hold). A user stored with other values, or stored but missing from
// the file, fails: the file must be the one the earlier runs used.
func (m *Migrator) Check(ctx context.Context, ms []WalletMigration) (MigrationCheck, error) {
	states, err := m.repo.WalletMigrations(ctx)
	if err != nil {
		return MigrationCheck{}, err
	}
	stored := make(map[string]MigrationState, len(states))
	for _, s := range states {
		stored[s.UserID] = s
	}
	var c MigrationCheck
	fail := func(userID, format string, args ...any) {
		c.Failures = append(c.Failures, MigrationFailure{UserID: userID, Problem: fmt.Sprintf(format, args...)})
	}
	for _, w := range ms {
		// Taken off first: a user in the file is never also reported as missing from it.
		s, ok := stored[w.UserID]
		delete(stored, w.UserID)
		if err := CheckMigration(w.OldWallet, w.NewPoints, w.CreatorLAKCarried, w.Shortfall); err != nil {
			fail(w.UserID, "computed: %v", err)
			continue
		}
		switch {
		case !ok:
			c.Pending = append(c.Pending, w)
		case s.OldWallet != w.OldWallet:
			fail(w.UserID, "%v", ErrMigrationMismatch)
		default:
			if err := CheckMigration(s.OldWallet, s.LedgerPoints, s.CreatorRowsLAK, s.Shortfall); err != nil {
				fail(w.UserID, "stored: %v", err)
				continue
			}
			c.Done++
		}
	}
	for _, s := range states {
		if _, left := stored[s.UserID]; left {
			fail(s.UserID, "migrated, but not in this file")
		}
	}
	return c, nil
}

// Apply writes one user's migration in one transaction (money rule 4): wallet lock, earn entry,
// opening creator row, record, wallet update, funder accounts (shadow switch on). false, nil: the user was already migrated with the
// same values (by an earlier or a concurrent run) and nothing was written.
func (m *Migrator) Apply(ctx context.Context, w WalletMigration) (bool, error) {
	if err := CheckMigration(w.OldWallet, w.NewPoints, w.CreatorLAKCarried, w.Shortfall); err != nil {
		return false, err
	}
	err := m.repo.InMigrationTx(ctx, func(tx MigrationTx) error {
		var wallet Wallet
		if w.NewPoints > 0 {
			var err error
			if wallet, err = tx.LockWallet(ctx, w.UserID); err != nil {
				return err
			}
		}
		if err := migrated(ctx, tx, w); err != nil {
			return err
		}
		now := m.now().UTC() // after the lock: see applyPost
		rec := MigrationRecord{WalletMigration: w, MigratedAt: now}
		entry := NewEntry{
			UserID: w.UserID, Type: TypeEarn, Category: CategoryAdmin, Amount: int(w.NewPoints),
			RuleKey: MigrationRuleKey(w.UserID), ActionDay: earn.LaoDay(now), FundedBy: FundedTripbuddy,
			Reason: ReasonMigration, SourceType: SourceMigration, SourceID: w.UserID, CreatedAt: now,
		}
		if w.NewPoints > 0 {
			e, inserted, err := tx.InsertEntry(ctx, entry)
			if err != nil {
				return err
			}
			if !inserted {
				return conflict(ctx, tx, w, "entry "+MigrationRuleKey(w.UserID))
			}
			rec.EntryID = e.ID
		}
		if w.CreatorLAKCarried > 0 {
			id, inserted, err := tx.InsertMigrationCreatorEarning(ctx, w.UserID, w.CreatorLAKCarried, now)
			if err != nil {
				return err
			}
			if !inserted {
				return conflict(ctx, tx, w, "creator row migration:"+w.UserID)
			}
			rec.CreatorEarningID = id
		}
		inserted, err := tx.InsertWalletMigration(ctx, rec)
		if err != nil {
			return err
		}
		if !inserted {
			return conflict(ctx, tx, w, "record")
		}
		if w.NewPoints == 0 {
			return nil
		}
		// An earn entry is activity (Spec B.2), so migrated points expire only after a year without any.
		if err := tx.ApplyToWallet(ctx, w.UserID, int(w.NewPoints), activityAt(TypeEarn, int(w.NewPoints), now)); err != nil {
			return err
		}
		// Like every other wallet write: an import run with the shadow on must keep the user's funder
		// accounts equal to the wallet, or cmd/reconcile pages a money bug that is not one.
		return applyShadow(ctx, tx, wallet.Balance, entry, rec.EntryID)
	})
	if errors.Is(err, errAlreadyMigrated) {
		return false, nil
	}
	return err == nil, err
}

// migrated returns errAlreadyMigrated when the user has a record with the same values,
// ErrMigrationMismatch when with other values, nil when there is none.
func migrated(ctx context.Context, tx MigrationTx, w WalletMigration) error {
	stored, ok, err := tx.WalletMigrationInputs(ctx, w.UserID)
	switch {
	case err != nil:
		return err
	case !ok:
		return nil
	case stored != w.OldWallet:
		return ErrMigrationMismatch
	}
	return errAlreadyMigrated
}

// conflict handles a unique key that already exists (money rule 3): a run that committed meanwhile
// is "already applied"; a key with no record was written by something else and is refused.
func conflict(ctx context.Context, tx MigrationTx, w WalletMigration, what string) error {
	if err := migrated(ctx, tx, w); err != nil {
		return err
	}
	return fmt.Errorf("%s already exists without a migration record", what)
}

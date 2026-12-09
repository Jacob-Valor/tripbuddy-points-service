package ledger

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
)

// Points expiry (Spec B.2, intent 0035): a daily job writes one expiry entry for the whole balance
// of each user whose last activity is [12] months ago or more.

// ExpiryBatch is how many candidates one read returns; each user is still its own transaction.
const ExpiryBatch = 500

// SourceWallet is the source_type of an expiry entry: the wallet itself expired (Spec B.1 example
// `wallet:42:expiry:42:1`).
const SourceWallet = "wallet"

// ExpiryReason is the entry's reason, shown in history.
const ExpiryReason = "Points expired: no activity within the expiry window"

// ErrExpiryRefused stops the job before it writes: wallets and ledger disagree, so a balance read
// from the wallet could be wrong (run cmd/reconcile, ops/expiry.md).
var ErrExpiryRefused = errors.New("expiry refused: wallets disagree with the ledger")

// ExpiryRuleKey is the Spec B.1 key `wallet:{user}:expiry:{user}:{seq}`; seq counts the user's
// expiries (a user who comes back and goes quiet again expires a second time with seq 2).
func ExpiryRuleKey(userID string, seq int) string {
	return fmt.Sprintf("%s:%s:%s:%s:%d", SourceWallet, userID, TypeExpiry, userID, seq)
}

// ExpiryCutoff returns the instant before which a last activity has expired at now, and the Lao
// date that ends the window. Whole Lao dates count: activity on Lao date D expires on the run of
// Lao date D + months (so "≥ [12] months ago", Spec B.2, by the Lao calendar, money rule 6).
func ExpiryCutoff(now time.Time, months int) (cutoff, windowEnd time.Time) {
	// Same day months back, clamped to that month's last day: AddDate would roll 29 Feb to 1 Mar
	// and expire a day early.
	y, m, d := now.In(earn.Lao).Date()
	first := time.Date(y, m-time.Month(months), 1, 0, 0, 0, 0, earn.Lao)
	end := time.Date(first.Year(), first.Month(), min(d, first.AddDate(0, 1, -1).Day()), 0, 0, 0, 0, earn.Lao)
	return end.AddDate(0, 0, 1).UTC(), earn.LaoDay(end)
}

// ExpiryCandidate is a wallet with points whose last activity is before the cutoff.
type ExpiryCandidate struct {
	UserID         string
	Balance        int
	LastActivityAt time.Time
}

// ExpiryRepo is the storage port of the expiry job; internal/ledger/pgrepo implements it.
type ExpiryRepo interface {
	Repo
	// ExpiryCandidates lists up to limit wallets with balance > 0 and last_activity_at < before,
	// with user_id > afterUser, by user_id. One statement, no lock.
	ExpiryCandidates(ctx context.Context, before time.Time, afterUser string, limit int) ([]ExpiryCandidate, error)
	// InExpiryTx runs fn in one write transaction; fn's error rolls it back.
	InExpiryTx(ctx context.Context, fn func(ExpiryTx) error) error
}

// ExpiryTx is one user's expiry transaction: the ledger writes plus the reads Spec B.2 repeats
// under the wallet lock.
type ExpiryTx interface {
	Tx
	// LockedPoints is the user's earn and refund points still locked at now (as GET /wallet).
	LockedPoints(ctx context.Context, userID string, now time.Time) (int, error)
	// ExpiryCount is how many expiry entries the user already has.
	ExpiryCount(ctx context.Context, userID string) (int, error)
}

// ExpiryOptions are the run's settings (config.Expiry).
type ExpiryOptions struct {
	Months   int  // inactivity window, > 0
	MaxUsers int  // per-run cap on users looked at, > 0
	Apply    bool // false = dry run: read and count, write nothing
}

// ExpiryRun is the run's summary. In a dry run Due/DuePoints are what an applied run would try;
// in an applied run Expired/ExpiredPoints were written and Skipped* were found changed under the
// lock.
type ExpiryRun struct {
	Cutoff        time.Time
	WindowEnd     time.Time // Lao date
	Due           int
	DuePoints     int64
	Expired       int
	ExpiredPoints int64
	SkippedActive int  // last_activity_at moved since the candidate read
	SkippedLocked int  // locked points > 0 (Spec B.2)
	SkippedEmpty  int  // balance already 0 (a concurrent run or spend)
	Capped        bool // more candidates remain after MaxUsers
}

// Expirer runs the expiry job (cmd/expire).
type Expirer struct {
	repo ExpiryRepo
	svc  *Service
	now  func() time.Time
}

func NewExpirer(repo ExpiryRepo, now func() time.Time) *Expirer {
	if now == nil {
		now = time.Now
	}
	return &Expirer{repo: repo, svc: NewService(repo, nil, earn.Settings{}, now), now: now}
}

// Run expires every candidate up to o.MaxUsers, one transaction per user. It refuses to start when
// any wallet disagrees with the ledger. On a write error it stops and returns the counts so far.
func (x *Expirer) Run(ctx context.Context, o ExpiryOptions) (ExpiryRun, error) {
	if o.Months <= 0 || o.MaxUsers <= 0 {
		return ExpiryRun{}, errors.New("ledger: expiry months and max users must be > 0")
	}
	var run ExpiryRun
	run.Cutoff, run.WindowEnd = ExpiryCutoff(x.now(), o.Months)
	sum, err := Reconcile(ctx, x.repo)
	if err != nil {
		return run, err
	}
	if len(sum.Mismatches) > 0 {
		return run, fmt.Errorf("%w: %d wallets", ErrExpiryRefused, len(sum.Mismatches))
	}
	after, seen := "", 0
	for seen < o.MaxUsers {
		limit := min(ExpiryBatch, o.MaxUsers-seen)
		cs, err := x.repo.ExpiryCandidates(ctx, run.Cutoff, after, limit)
		if err != nil {
			return run, err
		}
		for _, c := range cs {
			seen++
			after = c.UserID
			run.Due++
			run.DuePoints += int64(c.Balance)
			if !o.Apply {
				continue
			}
			if err := x.expireOne(ctx, c, &run); err != nil {
				return run, fmt.Errorf("user %s: %w", c.UserID, err)
			}
		}
		if len(cs) < limit {
			return run, nil
		}
	}
	more, err := x.repo.ExpiryCandidates(ctx, run.Cutoff, after, 1)
	run.Capped = len(more) > 0
	return run, err
}

// expireOne is Spec B.2 for one user: lock the wallet, re-read last_activity_at and locked points,
// skip a user who changed, and post the balance read under the lock as one expiry entry.
func (x *Expirer) expireOne(ctx context.Context, c ExpiryCandidate, run *ExpiryRun) error {
	var expired int
	var skip *int
	err := x.repo.InExpiryTx(ctx, func(tx ExpiryTx) error {
		w, err := tx.LockWallet(ctx, c.UserID)
		if err != nil {
			return err
		}
		switch {
		case w.Balance <= 0:
			skip = &run.SkippedEmpty
			return nil
		case w.LastActivityAt == nil || !w.LastActivityAt.Equal(c.LastActivityAt):
			skip = &run.SkippedActive
			return nil
		}
		locked, err := tx.LockedPoints(ctx, c.UserID, x.now())
		if err != nil {
			return err
		}
		if locked > 0 {
			skip = &run.SkippedLocked
			return nil
		}
		n, err := tx.ExpiryCount(ctx, c.UserID)
		if err != nil {
			return err
		}
		p, err := x.svc.PostEntry(ctx, tx, NewEntry{
			UserID: c.UserID, Type: TypeExpiry, Amount: -w.Balance, RuleKey: ExpiryRuleKey(c.UserID, n+1),
			FundedBy: FundedTripbuddy, Reason: ExpiryReason, SourceType: SourceWallet, SourceID: c.UserID,
		})
		if err != nil {
			return err
		}
		if p.Duplicate { // the key counted from the entries under the same lock: cannot be posted
			return fmt.Errorf("expiry %s already posted", ExpiryRuleKey(c.UserID, n+1))
		}
		expired = -p.Amount
		return nil
	})
	if err != nil {
		return err
	}
	if skip != nil {
		*skip++
		return nil
	}
	run.Expired++
	run.ExpiredPoints += int64(expired)
	return nil
}

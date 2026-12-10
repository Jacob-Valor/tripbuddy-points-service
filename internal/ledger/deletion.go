package ledger

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
)

// Account deletion (Spec §3.2, intent 0053): [30] days after user.deletion_requested, unless a
// newer user.deletion_cancelled came, a daily job writes one entry removing the whole balance. The
// entry type is expiry (the points are lost the same way and the shadow sends them to
// end:expired); source_type deletion tells the two apart.

// SourceDeletion is the source_type of a forfeit entry; its source_id is the request's version.
const SourceDeletion = "deletion"

// DeletionReason is the entry's reason, shown in history.
const DeletionReason = "Points lost: account deleted after the grace period"

// ErrDeletionRefused stops the job before it writes: wallets and ledger disagree (run
// cmd/reconcile, ops/deletion.md).
var ErrDeletionRefused = errors.New("deletion refused: wallets disagree with the ledger")

// DeletionRuleKey is `deletion:{version}:expiry:{user}:{seq}` (Spec B.1): one key per request, seq
// counting forfeits of the same request (points credited by staff after a first forfeit).
func DeletionRuleKey(userID string, version int64, seq int) string {
	return fmt.Sprintf("%s:%d:%s:%s:%d", SourceDeletion, version, TypeExpiry, userID, seq)
}

// DeletionCutoff is the latest requested_at whose grace has ended at now: requested_at + grace <=
// now. The voucher work (cancel open vouchers after the grace, Spec §3.2) uses the same cutoff.
func DeletionCutoff(now time.Time, grace time.Duration) time.Time { return now.Add(-grace) }

// DeletionDue is a pending deletion whose grace has ended and whose wallet holds points or who
// holds an open voucher.
type DeletionDue struct {
	UserID      string
	RequestedAt time.Time
	Version     int64
	Balance     int
	// OpenVoucherPoints is the cost of the user's open vouchers: an applied run refunds them just
	// before the forfeit, so they are forfeited too (less any open write-off the refund pays down).
	OpenVoucherPoints int
}

// DeletionRepo is the storage port of the deletion job; internal/ledger/pgrepo implements it.
type DeletionRepo interface {
	Repo
	// DeletionsDue lists up to limit pending deletions requested before before whose wallet balance
	// is > 0 or who hold an open voucher, with user_id > afterUser, by user_id. One statement, no lock.
	DeletionsDue(ctx context.Context, before time.Time, afterUser string, limit int) ([]DeletionDue, error)
	InDeletionTx(ctx context.Context, fn func(DeletionTx) error) error
}

// DeletionTx is one user's forfeit transaction.
type DeletionTx interface {
	Tx
	// DeletionForfeits is how many forfeit entries the request of that version already has.
	DeletionForfeits(ctx context.Context, userID string, version int64) (int, error)
}

// DeletionOptions are the run's settings (config.Deletion).
type DeletionOptions struct {
	Grace    time.Duration // > 0, [30 days]
	MaxUsers int           // > 0
	Apply    bool          // false = dry run
}

// DeletionRun is the run's summary, as ExpiryRun. DuePoints counts the balances and the points in
// open vouchers (refunded, then forfeited): at most what an applied run forfeits.
type DeletionRun struct {
	Cutoff          time.Time
	Due             int
	DuePoints       int64
	Forfeited       int
	ForfeitedPoints int64
	SkippedChanged  int // cancelled or re-requested since the candidate read
	SkippedEmpty    int // balance already 0
	// VouchersCancelled counts open vouchers cancelled and refunded just before their owner's
	// forfeit, so a deleted account leaves nothing redeemable (Spec §2.2, intent 0034).
	VouchersCancelled int
	Capped            bool
}

// Deleter runs the deletion job (cmd/deletion).
type Deleter struct {
	repo DeletionRepo
	svc  *Service
	now  func() time.Time
}

func NewDeleter(repo DeletionRepo, now func() time.Time) *Deleter {
	if now == nil {
		now = time.Now
	}
	return &Deleter{repo: repo, svc: NewService(repo, nil, earn.Settings{}, now), now: now}
}

// Run forfeits every due user up to o.MaxUsers, one transaction per user; it refuses to start when
// a wallet disagrees with the ledger and stops at the first write error.
func (d *Deleter) Run(ctx context.Context, o DeletionOptions) (DeletionRun, error) {
	if o.Grace <= 0 || o.MaxUsers <= 0 {
		return DeletionRun{}, errors.New("ledger: deletion grace and max users must be > 0")
	}
	run := DeletionRun{Cutoff: DeletionCutoff(d.now(), o.Grace)}
	sum, err := Reconcile(ctx, d.repo)
	if err != nil {
		return run, err
	}
	if len(sum.Mismatches) > 0 {
		return run, fmt.Errorf("%w: %d wallets", ErrDeletionRefused, len(sum.Mismatches))
	}
	after, seen := "", 0
	for seen < o.MaxUsers {
		limit := min(ExpiryBatch, o.MaxUsers-seen)
		cs, err := d.repo.DeletionsDue(ctx, run.Cutoff, after, limit)
		if err != nil {
			return run, err
		}
		for _, c := range cs {
			seen++
			after = c.UserID
			run.Due++
			run.DuePoints += int64(c.Balance) + int64(c.OpenVoucherPoints)
			if !o.Apply {
				continue
			}
			if err := d.forfeitOne(ctx, c, &run); err != nil {
				return run, fmt.Errorf("user %s: %w", c.UserID, err)
			}
		}
		if len(cs) < limit {
			return run, nil
		}
	}
	more, err := d.repo.DeletionsDue(ctx, run.Cutoff, after, 1)
	run.Capped = len(more) > 0
	return run, err
}

// forfeitOne forfeits one user in its own transaction and adds what it did to run.
func (d *Deleter) forfeitOne(ctx context.Context, c DeletionDue, run *DeletionRun) error {
	var out forfeitOutcome
	err := d.repo.InDeletionTx(ctx, func(tx DeletionTx) error {
		var err error
		out, err = d.forfeitInTx(ctx, tx, c, run)
		return err
	})
	if err != nil {
		return err
	}
	run.VouchersCancelled += out.cancelled
	if out.skip != nil {
		*out.skip++
		return nil
	}
	run.Forfeited++
	run.ForfeitedPoints += int64(out.forfeited)
	return nil
}

// forfeitOutcome is what one forfeit transaction did; skip is the run counter it adds to instead
// of a forfeit.
type forfeitOutcome struct {
	forfeited, cancelled int
	skip                 *int
}

// forfeitInTx locks the wallet, re-reads the deletion under the lock, cancels the open vouchers
// and posts the balance read under the lock, locked points included: the account is gone, nothing
// unlocks later.
func (d *Deleter) forfeitInTx(ctx context.Context, tx DeletionTx, c DeletionDue, run *DeletionRun) (forfeitOutcome, error) {
	var out forfeitOutcome
	w, err := tx.LockWallet(ctx, c.UserID)
	if err != nil {
		return out, err
	}
	due, err := deletionStillDue(ctx, tx, c, run.Cutoff)
	if err != nil {
		return out, err
	}
	if !due {
		out.skip = &run.SkippedChanged
		return out, nil
	}
	if out.cancelled, w, err = d.cancelBeforeForfeit(ctx, tx, c.UserID, w); err != nil {
		return out, err
	}
	if w.Balance <= 0 {
		out.skip = &run.SkippedEmpty
		return out, nil
	}
	out.forfeited, err = d.postForfeit(ctx, tx, c, w.Balance)
	return out, err
}

// deletionStillDue re-reads the deletion under the wallet lock: a cancel or a newer request that
// committed since the candidate read wins.
func deletionStillDue(ctx context.Context, tx DeletionTx, c DeletionDue, cutoff time.Time) (bool, error) {
	del, ok, err := tx.AccountDeletion(ctx, c.UserID)
	if err != nil {
		return false, err
	}
	return ok && del.Pending && del.Version == c.Version && !del.RequestedAt.After(cutoff), nil
}

// cancelBeforeForfeit cancels the user's open vouchers; when a refund moved the balance it reads
// the wallet again under the same lock.
func (d *Deleter) cancelBeforeForfeit(ctx context.Context, tx DeletionTx, userID string, w Wallet) (int, Wallet, error) {
	n, err := d.cancelOpenVouchers(ctx, tx, userID)
	if err != nil || n == 0 {
		return n, w, err
	}
	w, err = tx.LockWallet(ctx, userID)
	return n, w, err
}

// postForfeit posts the whole balance as the request's next forfeit and returns the points removed.
func (d *Deleter) postForfeit(ctx context.Context, tx DeletionTx, c DeletionDue, balance int) (int, error) {
	n, err := tx.DeletionForfeits(ctx, c.UserID, c.Version)
	if err != nil {
		return 0, err
	}
	key := DeletionRuleKey(c.UserID, c.Version, n+1)
	p, err := d.svc.PostEntry(ctx, tx, NewEntry{
		UserID: c.UserID, Type: TypeExpiry, Amount: -balance, RuleKey: key, FundedBy: FundedTripbuddy,
		Reason: DeletionReason, SourceType: SourceDeletion, SourceID: strconv.FormatInt(c.Version, 10),
	})
	if err != nil {
		return 0, err
	}
	if p.Duplicate { // the seq was counted under the same lock: cannot be posted already
		return 0, fmt.Errorf("deletion forfeit %s already posted", key)
	}
	return -p.Amount, nil
}

// cancelOpenVouchers cancels and refunds the user's open vouchers in the forfeit's transaction,
// which already holds the wallet lock (lock order wallet → voucher). The refunds are spendable at
// once because the forfeit right after takes the whole balance. Storage without vouchers has none.
func (d *Deleter) cancelOpenVouchers(ctx context.Context, tx DeletionTx, userID string) (int, error) {
	vt, ok := tx.(VoucherTx)
	if !ok {
		return 0, nil
	}
	ids, err := vt.OpenVouchersOfUser(ctx, userID)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, id := range ids {
		v, found, err := vt.LockVoucher(ctx, id)
		if err != nil {
			return n, err
		}
		if !found || v.Status != VoucherIssued {
			continue
		}
		c := VoucherClose{Status: VoucherCancelled, CancelReason: CancelUserDeleted, ClosedAt: d.now().UTC()}
		if _, err := d.svc.refundVoucher(ctx, vt, v, c, ReasonVoucherUserDeleted, 0); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

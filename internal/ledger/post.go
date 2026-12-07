package ledger

import (
	"context"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// Posted is the result of PostEntry; a duplicate carries the first posting's result.
type Posted struct {
	Entry      Entry // ID 0 when a take-back was clamped to nothing
	Amount     int   // the amount booked (a take-back may be clamped)
	WrittenOff int   // take-back points the balance no longer held, recorded in fraud_write_offs
	Duplicate  bool  // rule_key already posted: nothing moved again (money rule 3)
}

// WriteOff is a fraud_write_offs row: the part of a take-back already spent. Source is the
// take-back's rule_key, so a retry finds it.
type WriteOff struct {
	UserID string
	Source string
	Amount int
	Reason string
}

// PostEntry books one entry inside tx, which the caller opened: lock the wallet, return the first
// result when rule_key was already posted, check the balance, insert (created_at is set here),
// update the wallet, then the funder accounts (switch on). A take-back clamps at the balance and
// records the rest as a write-off (money rule 2); a take-back clamped to nothing has no entry and
// is recognised on retry by its write-off. Any other debit below 0 is INSUFFICIENT_BALANCE. Spend
// producers check spendability themselves (vouchers), as A does.
func (s *Service) PostEntry(ctx context.Context, tx Tx, e NewEntry) (Posted, error) {
	w, err := tx.LockWallet(ctx, e.UserID)
	if err != nil {
		return Posted{}, err
	}
	// Under the wallet lock, so a concurrent retry waits and then sees the first posting.
	if prior, ok, err := tx.PriorPosting(ctx, e.UserID, e.RuleKey); err != nil || ok {
		prior.Duplicate = ok
		return prior, err
	}
	// After the lock: see applyPost.
	e.CreatedAt = s.now().UTC()
	if e.ActionDay.IsZero() {
		e.ActionDay = earn.LaoDay(e.CreatedAt)
	}
	var p Posted
	if e.Type == TypeTakeBack && w.Balance+e.Amount < 0 {
		p.WrittenOff = -(w.Balance + e.Amount)
		e.Amount = -w.Balance
		if err := tx.InsertWriteOff(ctx, WriteOff{UserID: e.UserID, Source: e.RuleKey, Amount: p.WrittenOff, Reason: e.Reason}); err != nil {
			return Posted{}, err
		}
		if e.Amount == 0 {
			return p, nil
		}
	}
	if w.Balance+e.Amount < 0 {
		return Posted{}, apperr.New(apperr.Invalid, "INSUFFICIENT_BALANCE", "the balance cannot go below 0")
	}
	entry, inserted, err := tx.InsertEntry(ctx, e)
	if err != nil {
		return Posted{}, err
	}
	if !inserted { // checked above under the same lock; kept as the database's word
		return Posted{Duplicate: true}, nil
	}
	if err := tx.ApplyToWallet(ctx, e.UserID, e.Amount, activityAt(e.Type, e.Amount, e.CreatedAt)); err != nil {
		return Posted{}, err
	}
	if err := applyShadow(ctx, tx, w.Balance, e, entry.ID); err != nil {
		return Posted{}, err
	}
	p.Entry, p.Amount = entry, e.Amount
	return p, nil
}

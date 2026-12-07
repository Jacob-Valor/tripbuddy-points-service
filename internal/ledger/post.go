package ledger

import (
	"context"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// Posted is the result of PostEntry.
type Posted struct {
	Entry      Entry
	Amount     int  // the amount booked (a take-back may be clamped)
	WrittenOff int  // take-back points the balance no longer held; the caller records the write-off
	Duplicate  bool // rule_key already in the ledger: nothing moved (money rule 3)
}

// PostEntry books one entry inside tx, which the caller opened: lock the wallet, check the
// balance, insert (created_at is set here), update the wallet, then (switch on) the funder accounts. A take-back clamps at
// the balance (money rule 2); any other debit below 0 is INSUFFICIENT_BALANCE. Spend producers
// check spendability themselves (vouchers), as A does.
func (s *Service) PostEntry(ctx context.Context, tx AdjustmentTx, e NewEntry) (Posted, error) {
	// Read before the wallet lock, like the earn switches.
	shadow, err := s.shadowOn(ctx)
	if err != nil {
		return Posted{}, err
	}
	w, err := tx.LockWallet(ctx, e.UserID)
	if err != nil {
		return Posted{}, err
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
		if e.Amount == 0 {
			return p, nil
		}
	}
	entry, inserted, err := tx.InsertEntry(ctx, e)
	if err != nil {
		return Posted{}, err
	}
	// Duplicate first (money rule 3): a retry answers "already applied" even when the balance has
	// moved since. A refusal after the insert is an error, so the caller's transaction rolls back.
	if !inserted {
		return Posted{Duplicate: true}, nil
	}
	if w.Balance+e.Amount < 0 {
		return Posted{}, apperr.New(apperr.Invalid, "INSUFFICIENT_BALANCE", "the balance cannot go below 0")
	}
	if err := tx.ApplyToWallet(ctx, e.UserID, e.Amount, activityAt(e.Type, e.Amount, e.CreatedAt)); err != nil {
		return Posted{}, err
	}
	if shadow {
		if err := applyShadow(ctx, tx, w.Balance, e, entry.ID); err != nil {
			return Posted{}, err
		}
	}
	p.Entry, p.Amount = entry, e.Amount
	return p, nil
}

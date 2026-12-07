package ledger

import (
	"context"
	"errors"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

const (
	CategoryAdmin    = "admin"
	SourceAdjustment = "adjustment"
)

// ErrAlreadyApplied: the adjustment's rule_key is already in the ledger (a retried approval).
var ErrAlreadyApplied = errors.New("adjustment already applied")

// Adjustment is an approved staff correction of a user's balance (Spec B.1 type=admin). The caller
// (internal/adjust) has validated it; the ledger only keeps its own money invariant.
type Adjustment struct {
	ID         string // adjustment request id; the entry's rule_key is "adjustment:<ID>"
	UserID     string
	Amount     int // signed; never 0
	Reason     string
	ApprovalID string // the approved request's id when a second person was needed, else ""
}

// ApplyAdjustment posts the adjustment's entry inside tx, which the caller opened and will commit
// or roll back together with its own rows (request status, audit). The balance must not go below 0.
func (s *Service) ApplyAdjustment(ctx context.Context, tx AdjustmentTx, a Adjustment) (Entry, error) {
	shadow, err := s.shadowOn(ctx) // before the wallet lock, like the earn switches
	if err != nil {
		return Entry{}, err
	}
	w, err := tx.LockWallet(ctx, a.UserID)
	if err != nil {
		return Entry{}, err
	}
	now := s.now().UTC() // after the lock: see applyPost
	if w.Balance+a.Amount < 0 {
		return Entry{}, apperr.New(apperr.Invalid, "INSUFFICIENT_BALANCE", "the balance cannot go below 0")
	}
	e := NewEntry{
		UserID: a.UserID, Type: TypeAdmin, Category: CategoryAdmin, Amount: a.Amount,
		RuleKey: "adjustment:" + a.ID, ActionDay: earn.LaoDay(now), FundedBy: FundedTripbuddy,
		Reason: a.Reason, SourceType: SourceAdjustment, SourceID: a.ID, ApprovalID: a.ApprovalID, CreatedAt: now,
	}
	entry, inserted, err := tx.InsertEntry(ctx, e)
	if err != nil {
		return Entry{}, err
	}
	if !inserted {
		return Entry{}, ErrAlreadyApplied
	}
	if err := tx.ApplyToWallet(ctx, a.UserID, a.Amount, activityAt(TypeAdmin, a.Amount, now)); err != nil {
		return Entry{}, err
	}
	if shadow {
		return entry, applyShadow(ctx, tx, w.Balance, e, entry.ID)
	}
	return entry, nil
}

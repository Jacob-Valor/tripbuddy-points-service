package ledger

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
)

const (
	TypeAdmin        = "admin"
	CategoryAdmin    = "admin"
	SourceAdjustment = "adjustment"
)

// ErrAlreadyApplied: the adjustment's rule_key is already in the ledger (a retried approval).
var ErrAlreadyApplied = errors.New("adjustment already applied")

// Adjustment is an approved staff correction of a user's balance (Spec B.1 type=admin).
type Adjustment struct {
	ID         string // adjustment request id; the entry's rule_key is "adjustment:<ID>"
	UserID     string
	Amount     int // signed; never 0
	Reason     string
	ApprovedBy string
	ApprovalID string // the approved request's id when a second person was needed, else ""
}

// InAdjustment runs fn in one ledger transaction. fn writes its own rows (request status, audit)
// through tx's adapter and calls apply to post the entry; any error rolls everything back.
func (s *Service) InAdjustment(ctx context.Context, fn func(tx Tx, apply func(Adjustment) (Entry, error)) error) error {
	return s.repo.InTx(ctx, func(tx Tx) error {
		return fn(tx, func(a Adjustment) (Entry, error) { return s.applyAdjustment(ctx, tx, a) })
	})
}

func (s *Service) applyAdjustment(ctx context.Context, tx Tx, a Adjustment) (Entry, error) {
	switch {
	case a.ID == "" || a.UserID == "" || a.ApprovedBy == "":
		return Entry{}, invalid("adjustment needs id, user and approver")
	case a.Amount == 0:
		return Entry{}, invalid("amount must not be 0")
	case strings.TrimSpace(a.Reason) == "":
		return Entry{}, invalid("reason is required")
	}
	w, err := tx.LockWallet(ctx, a.UserID)
	if err != nil {
		return Entry{}, err
	}
	now := s.now().UTC().Truncate(time.Microsecond) // after the lock: see applyPost
	if w.Balance+a.Amount < 0 {
		return Entry{}, &Error{Code: "INSUFFICIENT_BALANCE", Message: "the balance cannot go below 0"}
	}
	entry, inserted, err := tx.InsertEntry(ctx, NewEntry{
		UserID: a.UserID, Type: TypeAdmin, Category: CategoryAdmin, Amount: a.Amount,
		RuleKey: "adjustment:" + a.ID, ActionDay: earn.LaoDay(now), FundedBy: FundedTripbuddy,
		Reason: a.Reason, SourceType: SourceAdjustment, SourceID: a.ID, ApprovalID: a.ApprovalID, CreatedAt: now,
	})
	if err != nil {
		return Entry{}, err
	}
	if !inserted {
		return Entry{}, ErrAlreadyApplied
	}
	// A credit counts as activity (v_wallet_ledger_mismatch); a debit does not.
	var activity *time.Time
	if a.Amount > 0 {
		activity = &now
	}
	return entry, tx.ApplyToWallet(ctx, a.UserID, a.Amount, activity)
}

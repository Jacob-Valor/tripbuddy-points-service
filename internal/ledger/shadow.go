package ledger

import (
	"context"
	"errors"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
)

// ShadowSwitchKey turns the funder-accounts shadow on (intent 0028). Migration 00021 seeds it off;
// off means nothing is written to funder_accounts and every write is exactly as before.
const ShadowSwitchKey = "ledger.funder_shadow"

// ShadowRule is the spend order the shadow debits with until the owner picks a default (intent
// 0028 open question).
const ShadowRule = SponsorFirst

// Gap reasons (the funder_shadow_gaps.reason CHECK).
const (
	GapShort  = "short"  // the funder accounts held less than A debited: shadow behind A, a finding
	GapLocked = "locked" // A spent points the shadow still holds locked (one lock per day): logged
)

// FunderTx moves a user's funder accounts inside the ledger write transaction.
type FunderTx interface {
	// LockFunderAccounts locks the user's funder accounts by funder, then day (after the wallet).
	LockFunderAccounts(ctx context.Context, userID string) ([]FunderBalance, error)
	// CreditFunder adds b.Balance to the (user, funder, day) account, creating it; the later
	// spendable_after of the two is kept.
	CreditFunder(ctx context.Context, userID string, b FunderBalance) error
	DebitFunder(ctx context.Context, userID string, d Draw) error
	InsertShadowGap(ctx context.Context, g ShadowGap) error
}

// ShadowGap is a shadow debit the funder accounts could not cover as A did.
type ShadowGap struct {
	EntryID int64
	UserID  string
	Reason  string
	Missing int
}

// shadowOn reads the switch before the write transaction, like the earn switches. No switch port
// (tests that do not wire one) is off.
func (s *Service) shadowOn(ctx context.Context) (bool, error) {
	if s.switches == nil {
		return false, nil
	}
	off, err := s.switches.Off(ctx, ShadowSwitchKey)
	return len(off) == 0, err
}

// applyShadow moves the user's funder accounts for entry e (id entryID), which A has just inserted
// and applied to the wallet in the same transaction; before is the wallet balance before e. It
// never refuses what A accepted: a debit the accounts cannot cover takes what exists and records a
// gap for cmd/reconcile.
func applyShadow(ctx context.Context, tx FunderTx, before int, e NewEntry, entryID int64) error {
	accts, err := tx.LockFunderAccounts(ctx, e.UserID)
	if err != nil {
		return err
	}
	if len(accts) == 0 && before > 0 {
		// First touch: open with the balance A already holds. Every point written before the shadow
		// is TripBuddy-funded (no sponsor earn exists yet); A keeps enforcing its own locks.
		open := FunderBalance{Funder: FundedTripbuddy, LaoDay: earn.LaoDay(e.CreatedAt), Balance: before}
		if err := tx.CreditFunder(ctx, e.UserID, open); err != nil {
			return err
		}
		accts = []FunderBalance{open}
	}
	if e.Amount > 0 {
		funder := FundedTripbuddy
		if IsSponsorFunder(e.FundedBy) {
			funder = e.FundedBy
		}
		return tx.CreditFunder(ctx, e.UserID, FunderBalance{Funder: funder, LaoDay: e.ActionDay, Balance: e.Amount, SpendableAfter: e.SpendableAfter})
	}
	need := -e.Amount
	var (
		draws  []Draw
		gap    *ShadowGap
		locked bool
	)
	if e.Type == TypeSpend {
		draws, err = ShadowRule.Spend(accts, need, e.CreatedAt)
		if locked = errors.Is(err, ErrInsufficient); err != nil && !locked {
			return err
		}
	}
	if e.Type != TypeSpend || locked {
		// Take-back, expiry, staff debit, or a spend the shadow sees as locked: A has decided the
		// amount, so take it in the same order with locked points included, clamped at what exists.
		var short int
		if draws, short, err = ShadowRule.Take(accts, need); err != nil {
			return err
		}
		switch {
		case short > 0:
			gap = &ShadowGap{EntryID: entryID, UserID: e.UserID, Reason: GapShort, Missing: short}
		case locked:
			gap = &ShadowGap{EntryID: entryID, UserID: e.UserID, Reason: GapLocked, Missing: need - spendable(accts, e)}
		}
	}
	for _, d := range draws {
		if err := tx.DebitFunder(ctx, e.UserID, d); err != nil {
			return err
		}
	}
	if gap != nil {
		return tx.InsertShadowGap(ctx, *gap)
	}
	return nil
}

func spendable(accts []FunderBalance, e NewEntry) int {
	n := 0
	for _, b := range accts {
		if b.SpendableAt(e.CreatedAt) {
			n += b.Balance
		}
	}
	return n
}

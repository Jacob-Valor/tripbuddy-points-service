package ledger

import (
	"context"
	"errors"
	"time"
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
	// ShadowOn reads ShadowSwitchKey in the transaction; a key with no row is on.
	ShadowOn(ctx context.Context) (bool, error)
	// LockFunderAccounts locks the user's funder accounts by funder, then day (after the wallet).
	LockFunderAccounts(ctx context.Context, userID string) ([]FunderBalance, error)
	// CreditFunder adds b.Balance to the (user, funder, day) account, creating it; the later
	// spendable_after of the two is kept.
	CreditFunder(ctx context.Context, userID string, b FunderBalance) error
	DebitFunder(ctx context.Context, userID string, d Draw) error
	InsertShadowGap(ctx context.Context, g ShadowGap) error
	// BudgetSlices reads the slice balances of a budget account without locking them (an earn
	// takes one slice; DrawSlice re-checks it under its row lock).
	BudgetSlices(ctx context.Context, account string) ([Slices]int, error)
	// DrawSlice takes amount from one slice when it still holds it; false when it no longer does.
	DrawSlice(ctx context.Context, account string, slice, amount int) (bool, error)
	InsertBudgetDraw(ctx context.Context, d BudgetDraw) error
}

// BudgetDraw is the budget slice an earn entry was paid from (intent 0030); Slice nil is a gap: no
// slice held the amount (hard stop), A paid the earn anyway.
type BudgetDraw struct {
	EntryID int64
	Account string
	Slice   *int
	Amount  int
}

// drawBudget takes a TripBuddy earn's points from one slice of its category budget, after the
// user's funder accounts (lock order: wallet → funder accounts → budget slice). The slice is the
// first from the user's home slice that holds the whole amount (PickSlice); when another earn
// empties it first, the pick is made again. When no slice holds it, nothing is drawn and the gap is
// recorded: A's earn is never refused or changed. Sponsor earns, admin entries and the old-wallet
// import draw nothing.
func drawBudget(ctx context.Context, tx FunderTx, e NewEntry, entryID int64) error {
	account, ok := CategoryBudget(e.Category)
	if e.Type != TypeEarn || entryFunder(e) != FundedTripbuddy || !ok {
		return nil
	}
	for range Slices {
		balances, err := tx.BudgetSlices(ctx, account)
		if err != nil {
			return err
		}
		s, err := PickSlice(e.UserID, balances, e.Amount)
		if errors.Is(err, ErrNoSlice) {
			break
		}
		if err != nil {
			return err
		}
		drawn, err := tx.DrawSlice(ctx, account, s, e.Amount)
		if err != nil {
			return err
		}
		if drawn {
			return tx.InsertBudgetDraw(ctx, BudgetDraw{EntryID: entryID, Account: account, Slice: &s, Amount: e.Amount})
		}
	}
	return tx.InsertBudgetDraw(ctx, BudgetDraw{EntryID: entryID, Account: account, Amount: e.Amount})
}

// ShadowGap is a shadow debit the funder accounts could not cover as A did.
type ShadowGap struct {
	EntryID int64
	UserID  string
	Reason  string
	Missing int
}

// OpeningDay is the Lao day of the account a user's pre-shadow balance opens on: no earn uses it,
// so a same-day earn's lock never spreads over the old points, and it is spent first by v2.
var OpeningDay = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

// applyShadow moves the user's funder accounts for entry e (id entryID), which A has just inserted
// and applied to the wallet in the same transaction; before is the wallet balance before e. It
// never refuses what A accepted: a debit the accounts cannot cover takes what exists and records a
// gap for cmd/reconcile.
//
// The switch is read here, inside the transaction and after the wallet lock: every write of a user
// then sees the same switch state as the write that opened the user's accounts, so a write that
// started before the switch turned on cannot slip past them (a pool read would also need a second
// connection while this one holds the transaction).
func applyShadow(ctx context.Context, tx FunderTx, before int, e NewEntry, entryID int64) error {
	if on, err := tx.ShadowOn(ctx); err != nil || !on {
		return err
	}
	accts, err := tx.LockFunderAccounts(ctx, e.UserID)
	if err != nil {
		return err
	}
	if len(accts) == 0 && before > 0 {
		// First touch: open with the balance A already holds. Every point written before the shadow
		// is TripBuddy-funded (no sponsor earn exists yet); A keeps enforcing its own locks.
		open := FunderBalance{Funder: FundedTripbuddy, LaoDay: OpeningDay, Balance: before}
		if err := tx.CreditFunder(ctx, e.UserID, open); err != nil {
			return err
		}
		accts = []FunderBalance{open}
	}
	if e.Amount > 0 {
		if err := tx.CreditFunder(ctx, e.UserID, FunderBalance{Funder: entryFunder(e), LaoDay: e.ActionDay, Balance: e.Amount, SpendableAfter: e.SpendableAfter}); err != nil {
			return err
		}
		return drawBudget(ctx, tx, e, entryID)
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
		// A has decided the amount, so take it with locked points included, clamped at what exists.
		// A take-back, reversal, expiry or staff debit takes the entry's own funder first (design
		// §6 flows); a spend the shadow sees as locked keeps the spend order.
		var short int
		if locked {
			draws, short, err = ShadowRule.Take(accts, need)
		} else {
			draws, short, err = ShadowRule.TakeFirst(entryFunder(e), accts, need)
		}
		if err != nil {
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

// entryFunder is the funder account an entry credits or debits first: its sponsor, else TripBuddy.
func entryFunder(e NewEntry) string {
	if IsSponsorFunder(e.FundedBy) {
		return e.FundedBy
	}
	return FundedTripbuddy
}

package ledger

import (
	"context"
	"errors"
	"fmt"
	"strings"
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
	// InsertEntryMoves stores the entry's moves as entry_moves rows seq 1, 2, … in order, each at
	// the entry's created_at (intent 0033).
	InsertEntryMoves(ctx context.Context, entryID int64, at time.Time, moves []EntryMove) error
	// BudgetSlices reads the slice balances of a budget account without locking them (an earn
	// takes one slice; DrawSlice re-checks it under its row lock).
	BudgetSlices(ctx context.Context, account string) ([Slices]int, error)
	// DrawSlice takes amount from one slice when it still holds it; false when it no longer does,
	// and then it holds no lock on the slice.
	DrawSlice(ctx context.Context, account string, slice, amount int) (bool, error)
	InsertBudgetDraw(ctx context.Context, d BudgetDraw) error
	// CreditEndSlice adds amount to one slice of an end account (intent 0036); never refused. It
	// is the transaction's only end slice lock, so it never waits while holding another.
	CreditEndSlice(ctx context.Context, account string, slice, amount int) error
	// LockEndSlices locks every slice of an end account in slice order and reads them: the only way
	// a debit locks end slices, so two debits never hold one slice each while waiting on the other.
	LockEndSlices(ctx context.Context, account string) ([Slices]int, error)
	// DebitEndSlice takes amount from a slice locked by LockEndSlices that holds it.
	DebitEndSlice(ctx context.Context, account string, slice, amount int) error
	InsertEndSliceGap(ctx context.Context, g EndSliceGap) error
}

// EndSliceGap is a move out of an end account its slices could not give (intent 0036): points that
// reached the end before the shadow kept its slices. A's write is never refused or changed for it.
type EndSliceGap struct {
	EntryID int64
	Account string
	Missing int
}

// ErrTwoEndAccounts: an entry's moves reach two end accounts. No flow does that; the write fails
// rather than guess which end account changed.
var ErrTwoEndAccounts = errors.New("an entry's moves reach two end accounts")

// EndChange is what an entry's moves do to the one end account they reach (intent 0036 req. 3):
// moves into it minus moves out of it. A zero Account and 0 when no move reaches an end account.
func EndChange(moves []EntryMove) (Account, int, error) {
	var (
		end    Account
		change int
	)
	add := func(acct Account, amount int) error {
		if acct.Kind != KindEnd {
			return nil
		}
		if end.Kind == KindEnd && end != acct {
			return fmt.Errorf("%w: %s and %s", ErrTwoEndAccounts, end, acct)
		}
		end, change = acct, change+amount
		return nil
	}
	for _, m := range moves {
		if err := add(m.To, m.Amount); err != nil {
			return Account{}, 0, err
		}
		if err := add(m.From, -m.Amount); err != nil {
			return Account{}, 0, err
		}
	}
	return end, change, nil
}

// applyEndSlice moves the end account the entry's moves reach (intent 0036), last in the lock order
// (wallet → funder accounts → budget slice → end slice). A credit goes to the user's home slice. A
// debit locks the account's 16 slices in slice order, then takes the home slice when it holds all of
// it, else what the fullest slices hold (TakeEnd); the rest is a gap. A slice never goes below 0
// and A is never refused. A debit never locks the home slice alone first: under READ COMMITTED a
// conditional UPDATE whose re-check fails keeps the row locked, and a later 0→15 lock could then
// deadlock with another debit doing the same on a different home slice.
func applyEndSlice(ctx context.Context, tx FunderTx, e NewEntry, entryID int64, moves []EntryMove) error {
	end, change, err := EndChange(moves)
	if err != nil || change == 0 {
		return err
	}
	account, home := end.String(), HomeSlice(e.UserID)
	if change > 0 {
		return tx.CreditEndSlice(ctx, account, home, change)
	}
	balances, err := tx.LockEndSlices(ctx, account)
	if err != nil {
		return err
	}
	take, missing := TakeEnd(balances, home, -change)
	for s, n := range take {
		if n > 0 {
			if err := tx.DebitEndSlice(ctx, account, s, n); err != nil {
				return err
			}
		}
	}
	if missing > 0 {
		return tx.InsertEndSliceGap(ctx, EndSliceGap{EntryID: entryID, Account: account, Missing: missing})
	}
	return nil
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

// EntryMove is one entry_moves row: a Move the shadow made for a ledger entry, the funder of the
// user account it touched and, for a spend, the spend rule that ordered it (M11; 0 otherwise).
type EntryMove struct {
	Move
	Funder      string
	RuleVersion RuleVersion
}

// OpeningDay is the Lao day of the account a user's pre-shadow balance opens on: no earn uses it,
// so a same-day earn's lock never spreads over the old points, and it is spent first by v2.
var OpeningDay = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

// OpeningBudget is the budget the opening move comes from: the TripBuddy-funded points a user held
// before the shadow opened their accounts, whose categories the wallet total no longer tells.
const OpeningBudget = "opening"

// applyShadow moves the user's funder accounts for entry e (id entryID), which A has just inserted
// and applied to the wallet in the same transaction; before is the wallet balance before e. It
// never refuses what A accepted: a debit the accounts cannot cover takes what exists and records a
// gap for cmd/reconcile. Every account change is also stored as an entry move (intent 0033).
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
	var moves []EntryMove
	if len(accts) == 0 && before > 0 {
		// First touch: open with the balance A already holds. Every point written before the shadow
		// is TripBuddy-funded (no sponsor earn exists yet); A keeps enforcing its own locks.
		open := FunderBalance{Funder: FundedTripbuddy, LaoDay: OpeningDay, Balance: before}
		if err := tx.CreditFunder(ctx, e.UserID, open); err != nil {
			return err
		}
		accts = []FunderBalance{open}
		moves = append(moves, EntryMove{Move: Move{From: Account{Kind: KindBudget, Name: OpeningBudget},
			To: userAccount(e.UserID, FundedTripbuddy), Amount: before}, Funder: FundedTripbuddy})
	}
	if e.Amount > 0 {
		funder := entryFunder(e)
		if err := tx.CreditFunder(ctx, e.UserID, FunderBalance{Funder: funder, LaoDay: e.ActionDay, Balance: e.Amount, SpendableAfter: e.SpendableAfter}); err != nil {
			return err
		}
		moves = append(moves, EntryMove{Move: Move{From: creditSource(e), To: userAccount(e.UserID, funder), Amount: e.Amount}, Funder: funder})
		if err := tx.InsertEntryMoves(ctx, entryID, e.CreatedAt, moves); err != nil {
			return err
		}
		if err := drawBudget(ctx, tx, e, entryID); err != nil {
			return err
		}
		return applyEndSlice(ctx, tx, e, entryID, moves)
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
		// §6 flows), and a take-back of one entry that entry's own day account first; a spend the
		// shadow sees as locked keeps the spend order.
		var short int
		if locked {
			draws, short, err = ShadowRule.Take(accts, need)
		} else {
			draws, short, err = ShadowRule.TakeFirst(entryFunder(e), e.ReversesDay, accts, need)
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
	if len(draws) > 0 {
		debits, err := debitMoves(e, draws)
		if err != nil {
			return err
		}
		moves = append(moves, debits...)
	}
	if len(moves) > 0 {
		if err := tx.InsertEntryMoves(ctx, entryID, e.CreatedAt, moves); err != nil {
			return err
		}
		if err := applyEndSlice(ctx, tx, e, entryID, moves); err != nil {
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
func entryFunder(e NewEntry) string { return funderOf(e.FundedBy) }

// funderOf maps a funded_by value to its funder account: the sponsor, else TripBuddy.
func funderOf(fundedBy string) string {
	if IsSponsorFunder(fundedBy) {
		return fundedBy
	}
	return FundedTripbuddy
}

// userAccount is a user's funder account. Unlike UserAccount it does not refuse a user id holding
// ':' (the shadow never fails A's write over a key); readers take the user from the entry.
func userAccount(userID, funder string) Account {
	return Account{Kind: KindUser, UserID: userID, Funder: funder}
}

// shadowUserAccount is userAccount as drawMoves' account constructor.
func shadowUserAccount(userID string) func(funder string) (Account, error) {
	return func(funder string) (Account, error) { return userAccount(userID, funder), nil }
}

// creditSource is where a credit's points come from (design §6): a sponsor-funded earn or staff
// credit from the sponsor's account; a TripBuddy one from the budget its category draws
// (CategoryBudget, the names intent 0030 seeds), or budget:system for a category no earn budget
// pays (admin: staff credits and the wallet import); a credit that undoes an end (a refunded
// spend, a lifted take-back or expiry) from that end account.
func creditSource(e NewEntry) Account {
	switch e.Type {
	case TypeSpend, TypeRefund:
		return Account{Kind: KindEnd, Name: EndRedeemed}
	case TypeTakeBack:
		return Account{Kind: KindEnd, Name: EndTakenBack}
	case TypeExpiry:
		return Account{Kind: KindEnd, Name: EndExpired}
	}
	if sid, ok := strings.CutPrefix(e.FundedBy, sponsorPrefix); ok {
		return Account{Kind: KindSponsor, Name: sid}
	}
	if b, ok := categoryBudgets[e.Category]; ok { // CategoryBudget's map, as an Account
		return Account{Kind: KindBudget, Name: b}
	}
	return Account{Kind: KindBudget, Name: BudgetSystem}
}

// debitEnd is where a debit's points finish (design §6): a spend is redeemed, an expiry expired;
// a take-back, staff debit or any other debit is taken back.
func debitEnd(entryType string) Account {
	switch entryType {
	case TypeSpend:
		return Account{Kind: KindEnd, Name: EndRedeemed}
	case TypeExpiry:
		return Account{Kind: KindEnd, Name: EndExpired}
	}
	return Account{Kind: KindEnd, Name: EndTakenBack}
}

// debitMoves turns a debit's draws (at least one) into one move per funder account (its days add
// up), in draw order, through drawMoves; a spend's moves carry ShadowRule.
func debitMoves(e NewEntry, draws []Draw) ([]EntryMove, error) {
	moves, err := drawMoves(shadowUserAccount(e.UserID), draws, debitEnd(e.Type))
	if err != nil {
		return nil, err
	}
	var version RuleVersion
	if e.Type == TypeSpend {
		version = ShadowRule
	}
	out := make([]EntryMove, 0, len(moves))
	for _, m := range moves {
		out = append(out, EntryMove{Move: m, Funder: m.From.Funder, RuleVersion: version})
	}
	return out, nil
}

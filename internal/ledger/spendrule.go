package ledger

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// RuleVersion is the spend order a debit follows, stamped on its moves (money rule M11).
type RuleVersion int

const (
	// SponsorFirst (v1): sponsor accounts first, oldest Lao day first among them (then sponsor id),
	// then TripBuddy oldest day first.
	SponsorFirst RuleVersion = 1
	// OldestDayFirst (v2): oldest Lao day first; within one day sponsors before TripBuddy.
	OldestDayFirst RuleVersion = 2
)

// FunderBalance is one stored funder account: a user's points from one funder earned on one Lao
// day. SpendableAfter is set while some of them are locked (M10); nil means spendable.
type FunderBalance struct {
	Funder         string
	LaoDay         time.Time
	Balance        int
	SpendableAfter *time.Time
}

// SpendableAt reports whether the balance may be spent at at (not before spendable_after).
func (b FunderBalance) SpendableAt(at time.Time) bool {
	return b.SpendableAfter == nil || !at.Before(*b.SpendableAfter)
}

// Draw is the part of a debit taken from one funder account.
type Draw struct {
	Funder string
	LaoDay time.Time
	Amount int
}

var (
	ErrRuleVersion  = errors.New("unknown spend rule version")
	ErrDrawAmount   = errors.New("a debit must be above 0")
	ErrInsufficient = errors.New("not enough spendable points: the balance cannot go below 0")
)

// Valid reports whether v is a known spend rule (1 or 2, the entry_moves.rule_version CHECK).
func (v RuleVersion) Valid() bool { return v == SponsorFirst || v == OldestDayFirst }

// Order returns the accounts in v's spend order (a sorted copy; the input is not changed).
func (v RuleVersion) Order(accts []FunderBalance) []FunderBalance {
	out := slices.Clone(accts)
	slices.SortStableFunc(out, v.compare)
	return out
}

// compare is v's spend order: rank (sponsor before TripBuddy) and Lao day, in v's precedence, then
// funder.
func (v RuleVersion) compare(a, b FunderBalance) int {
	byRank := boolRank(!IsSponsorFunder(a.Funder)) - boolRank(!IsSponsorFunder(b.Funder))
	byDay := a.LaoDay.Compare(b.LaoDay)
	first, second := byRank, byDay
	if v == OldestDayFirst {
		first, second = byDay, byRank
	}
	if first != 0 {
		return first
	}
	if second != 0 {
		return second
	}
	return strings.Compare(a.Funder, b.Funder)
}

// takeOrder is TakeFirst's order: funder's accounts first, each group in v's order. A set day (the
// action day of the entry a take-back reverses, intent 0032) puts funder's account of that day first.
func (v RuleVersion) takeOrder(funder string, day time.Time) func(a, b FunderBalance) int {
	return func(a, b FunderBalance) int {
		if r := boolRank(a.Funder != funder) - boolRank(b.Funder != funder); r != 0 {
			return r
		}
		if !day.IsZero() {
			if r := boolRank(!a.LaoDay.Equal(day)) - boolRank(!b.LaoDay.Equal(day)); r != 0 {
				return r
			}
		}
		return v.compare(a, b)
	}
}

// Spend picks the accounts that pay a spend of amount at at, in v's order, from spendable points
// only. All or nothing: less spendable than amount is ErrInsufficient (M2, M10).
func (v RuleVersion) Spend(accts []FunderBalance, amount int, at time.Time) ([]Draw, error) {
	if !v.Valid() {
		return nil, fmt.Errorf("%w: %d", ErrRuleVersion, v)
	}
	if amount <= 0 {
		return nil, ErrDrawAmount
	}
	draws, short := draw(v.Order(accts), amount, func(b FunderBalance) bool { return b.SpendableAt(at) })
	if short > 0 {
		return nil, ErrInsufficient
	}
	return draws, nil
}

// Take picks the accounts a take-back, expiry or staff debit comes from, in v's order, locked
// points included. It clamps at what exists: short is the part no account holds, which the caller
// records (A writes it to fraud_write_offs) and never takes below 0.
func (v RuleVersion) Take(accts []FunderBalance, amount int) (draws []Draw, short int, err error) {
	if !v.Valid() {
		return nil, 0, fmt.Errorf("%w: %d", ErrRuleVersion, v)
	}
	if amount <= 0 {
		return nil, 0, ErrDrawAmount
	}
	draws, short = draw(v.Order(accts), amount, func(FunderBalance) bool { return true })
	return draws, short, nil
}

// TakeFirst is Take with funder's accounts before all others: a reversal, take-back or staff debit
// of points one funder paid comes back from that funder first. When day is set (a take-back of one
// entry, intent 0032) the (funder, day) account the entry credited comes first, then the funder's
// other days oldest first, so the reversed points leave with their own lock.
func (v RuleVersion) TakeFirst(funder string, day time.Time, accts []FunderBalance, amount int) (draws []Draw, short int, err error) {
	if !v.Valid() {
		return nil, 0, fmt.Errorf("%w: %d", ErrRuleVersion, v)
	}
	if amount <= 0 {
		return nil, 0, ErrDrawAmount
	}
	ordered := slices.Clone(accts)
	slices.SortStableFunc(ordered, v.takeOrder(funder, day))
	draws, short = draw(ordered, amount, func(FunderBalance) bool { return true })
	return draws, short, nil
}

func boolRank(b bool) int {
	if b {
		return 1
	}
	return 0
}

// draw takes amount from ordered accounts that usable accepts, in order; it returns the shortfall.
func draw(ordered []FunderBalance, amount int, usable func(FunderBalance) bool) ([]Draw, int) {
	var draws []Draw
	left := amount
	for _, b := range ordered {
		if left == 0 {
			break
		}
		if b.Balance <= 0 || !usable(b) {
			continue
		}
		take := min(b.Balance, left)
		draws = append(draws, Draw{Funder: b.Funder, LaoDay: b.LaoDay, Amount: take})
		left -= take
	}
	return draws, left
}

// DrawMoves turns draws into the move set user:{id}:{funder} → to, one move per funder in draw
// order (the days of one funder add up into one move), validated.
func DrawMoves(userID string, draws []Draw, to Account) ([]Move, error) {
	return drawMoves(func(funder string) (Account, error) { return UserAccount(userID, funder) }, draws, to)
}

// drawMoves is DrawMoves with the user account built by account: the shadow passes one that never
// refuses a user id (userAccount), the rest of the move set is checked the same way.
func drawMoves(account func(funder string) (Account, error), draws []Draw, to Account) ([]Move, error) {
	var moves []Move
	at := map[string]int{}
	for _, d := range draws {
		if i, ok := at[d.Funder]; ok {
			moves[i].Amount += d.Amount
			continue
		}
		from, err := account(d.Funder)
		if err != nil {
			return nil, err
		}
		at[d.Funder] = len(moves)
		moves = append(moves, Move{From: from, To: to, Amount: d.Amount})
	}
	if err := ValidateMoves(moves); err != nil {
		return nil, err
	}
	return moves, nil
}

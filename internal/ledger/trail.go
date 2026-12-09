package ledger

import (
	"fmt"
	"slices"
	"time"
)

// Earn trail (intent 0031): which credit entries paid each debit of one user, replayed from the
// ledger with the funder-account rules of the shadow (applyShadow), but per entry instead of per
// (funder, day). No endpoint reads it yet; the month close sums what each credit still holds.

// TrailEntry is one of a user's ledger entries, in write order (id). Amount > 0 is a credit to
// funderOf(FundedBy) for LaoDay, locked until SpendableAfter; Amount < 0 is a debit.
type TrailEntry struct {
	ID             int64
	Type           string
	Amount         int
	FundedBy       string
	LaoDay         time.Time
	SpendableAfter *time.Time
	At             time.Time // created_at: a spend uses what is spendable at this instant (M10)
	ReversesDay    time.Time // action_day of the entry a take-back reverses (intent 0032); zero for none
}

// TrailLink is one part of a debit: DebitID took Amount from credit entry CreditID.
type TrailLink struct {
	DebitID  int64
	CreditID int64
	Funder   string
	LaoDay   time.Time
	Amount   int
}

// TrailLot is a credit entry and what it still holds (Balance).
type TrailLot struct {
	CreditID int64
	FunderBalance
}

// Trail is the replay of one user's entries.
type Trail struct {
	Links []TrailLink   // debits in write order, each in the order it drew
	Held  []TrailLot    // credits still holding points, in write order
	Short map[int64]int // debit id → points no credit held; never set while the ledger keeps M2
}

// EarnTrail replays entries (one user, write order) with v and returns which credits paid each
// debit. The order is the shadow's: a spend takes spendable points in v's order (all points in v's
// order when the spendable ones do not cover it: A decided, a lock is per entry here); any other
// debit takes its own funder first (TakeFirst). Inside one funder and day the oldest credit pays first.
func (v RuleVersion) EarnTrail(entries []TrailEntry) (Trail, error) {
	if !v.Valid() {
		return Trail{}, fmt.Errorf("%w: %d", ErrRuleVersion, v)
	}
	var (
		t    Trail
		lots []TrailLot
	)
	for _, e := range entries {
		if e.Amount == 0 {
			return Trail{}, fmt.Errorf("entry %d: %w", e.ID, ErrDrawAmount)
		}
		if e.Amount > 0 {
			lots = append(lots, TrailLot{CreditID: e.ID, FunderBalance: FunderBalance{
				Funder: funderOf(e.FundedBy), LaoDay: e.LaoDay, Balance: e.Amount, SpendableAfter: e.SpendableAfter}})
			continue
		}
		need := -e.Amount
		usable := func(FunderBalance) bool { return true }
		order := v.takeOrder(funderOf(e.FundedBy), e.ReversesDay)
		if e.Type == TypeSpend {
			order = v.compare
			if spendableLots(lots, e.At) >= need {
				usable = func(b FunderBalance) bool { return b.SpendableAt(e.At) }
			}
		}
		// Lots are in write order, so a stable sort keeps the oldest credit first within a funder and day.
		ordered := slices.Clone(lots)
		slices.SortStableFunc(ordered, func(a, b TrailLot) int { return order(a.FunderBalance, b.FunderBalance) })
		taken := map[int64]int{}
		for _, l := range ordered {
			if need == 0 {
				break
			}
			if !usable(l.FunderBalance) {
				continue
			}
			n := min(l.Balance, need)
			taken[l.CreditID] = n
			need -= n
			t.Links = append(t.Links, TrailLink{DebitID: e.ID, CreditID: l.CreditID, Funder: l.Funder, LaoDay: l.LaoDay, Amount: n})
		}
		if need > 0 {
			if t.Short == nil {
				t.Short = map[int64]int{}
			}
			t.Short[e.ID] = need
		}
		lots = slices.DeleteFunc(lots, func(l TrailLot) bool { return l.Balance == taken[l.CreditID] })
		for i := range lots {
			lots[i].Balance -= taken[lots[i].CreditID]
		}
	}
	t.Held = lots
	return t, nil
}

func spendableLots(lots []TrailLot, at time.Time) int {
	n := 0
	for _, l := range lots {
		if l.SpendableAt(at) {
			n += l.Balance
		}
	}
	return n
}

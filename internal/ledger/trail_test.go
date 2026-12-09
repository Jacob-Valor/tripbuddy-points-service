package ledger_test

import (
	"errors"
	"maps"
	"reflect"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
)

func nov(day int) time.Time { return time.Date(2026, 11, day, 0, 0, 0, 0, time.UTC) }

const scola = "sponsor:s_cola"

func credit(id int64, fundedBy string, amount, day int) ledger.TrailEntry {
	return ledger.TrailEntry{ID: id, Type: ledger.TypeEarn, Amount: amount, FundedBy: fundedBy, LaoDay: nov(day), At: nov(day).Add(3 * time.Hour)}
}

func trailDebit(id int64, typ, fundedBy string, amount, day int) ledger.TrailEntry {
	return ledger.TrailEntry{ID: id, Type: typ, Amount: -amount, FundedBy: fundedBy, LaoDay: nov(day), At: nov(day).Add(3 * time.Hour)}
}

func link(debitID, creditID int64, funder string, day, amount int) ledger.TrailLink {
	return ledger.TrailLink{DebitID: debitID, CreditID: creditID, Funder: funder, LaoDay: nov(day), Amount: amount}
}

func TestEarnTrail(t *testing.T) {
	locked := credit(2, scola, 30, 2)
	until := nov(9)
	locked.SpendableAfter = &until
	tb := ledger.FundedTripbuddy
	cases := []struct {
		name    string
		v       ledger.RuleVersion
		entries []ledger.TrailEntry
		links   []ledger.TrailLink
		held    map[int64]int // credit id → points it still holds
		short   map[int64]int
	}{
		{
			name: "v1 sponsor first, partial earns, oldest day first inside TripBuddy",
			v:    ledger.SponsorFirst,
			entries: []ledger.TrailEntry{credit(1, tb, 100, 1), credit(2, scola, 20, 2), credit(3, tb, 50, 3),
				trailDebit(4, ledger.TypeSpend, tb, 60, 4), trailDebit(5, ledger.TypeSpend, tb, 70, 5)},
			links: []ledger.TrailLink{link(4, 2, scola, 2, 20), link(4, 1, tb, 1, 40), link(5, 1, tb, 1, 60), link(5, 3, tb, 3, 10)},
			held:  map[int64]int{3: 40},
		},
		{
			name: "v2 oldest day first, sponsor and TripBuddy mixed",
			v:    ledger.OldestDayFirst,
			entries: []ledger.TrailEntry{credit(1, tb, 100, 1), credit(2, scola, 20, 2), credit(3, tb, 50, 3),
				trailDebit(4, ledger.TypeSpend, tb, 60, 4), trailDebit(5, ledger.TypeSpend, tb, 70, 5)},
			links: []ledger.TrailLink{link(4, 1, tb, 1, 60), link(5, 1, tb, 1, 40), link(5, 2, scola, 2, 20), link(5, 3, tb, 3, 10)},
			held:  map[int64]int{3: 40},
		},
		{
			name:    "one funder and day: the older entry pays first",
			v:       ledger.SponsorFirst,
			entries: []ledger.TrailEntry{credit(1, tb, 10, 1), credit(2, tb, 10, 1), trailDebit(3, ledger.TypeSpend, tb, 15, 2)},
			links:   []ledger.TrailLink{link(3, 1, tb, 1, 10), link(3, 2, tb, 1, 5)},
			held:    map[int64]int{2: 5},
		},
		{
			name: "take-backs take their own funder first, spend order after",
			v:    ledger.SponsorFirst,
			entries: []ledger.TrailEntry{credit(1, tb, 100, 1), credit(2, scola, 50, 2),
				trailDebit(3, ledger.TypeTakeBack, tb, 30, 3), trailDebit(4, ledger.TypeTakeBack, scola, 60, 4)},
			links: []ledger.TrailLink{link(3, 1, tb, 1, 30), link(4, 2, scola, 2, 50), link(4, 1, tb, 1, 10)},
			held:  map[int64]int{1: 60},
		},
		{
			name: "a post-deleted take-back takes the day of the entry it reverses first, as the shadow",
			v:    ledger.SponsorFirst,
			entries: []ledger.TrailEntry{credit(1, tb, 100, 1), credit(2, tb, 30, 2),
				{ID: 3, Type: ledger.TypeTakeBack, Amount: -40, FundedBy: tb, LaoDay: nov(3), ReversesDay: nov(2), At: nov(3)}},
			links: []ledger.TrailLink{link(3, 2, tb, 2, 30), link(3, 1, tb, 1, 10)},
			held:  map[int64]int{1: 90},
		},
		{
			name:    "a debit beyond what is held is short, never below 0",
			v:       ledger.SponsorFirst,
			entries: []ledger.TrailEntry{credit(1, tb, 10, 1), trailDebit(2, ledger.TypeTakeBack, tb, 15, 2)},
			links:   []ledger.TrailLink{link(2, 1, tb, 1, 10)},
			held:    map[int64]int{},
			short:   map[int64]int{2: 5},
		},
		{
			name: "a spend skips locked points; when spendable ones fall short it takes locked ones too (A decided)",
			v:    ledger.SponsorFirst,
			entries: []ledger.TrailEntry{credit(1, tb, 50, 1), locked,
				trailDebit(3, ledger.TypeSpend, tb, 40, 3), trailDebit(4, ledger.TypeSpend, tb, 30, 4)},
			links: []ledger.TrailLink{link(3, 1, tb, 1, 40), link(4, 2, scola, 2, 30)},
			held:  map[int64]int{1: 10},
		},
		{
			name: "a refund is a new credit of its own day",
			v:    ledger.SponsorFirst,
			entries: []ledger.TrailEntry{credit(1, tb, 10, 1), trailDebit(2, ledger.TypeSpend, tb, 10, 2),
				{ID: 3, Type: ledger.TypeRefund, Amount: 10, FundedBy: tb, LaoDay: nov(3)}, trailDebit(4, ledger.TypeExpiry, tb, 4, 4)},
			links: []ledger.TrailLink{link(2, 1, tb, 1, 10), link(4, 3, tb, 3, 4)},
			held:  map[int64]int{3: 6},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := c.v.EarnTrail(c.entries)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got.Links, c.links) {
				t.Errorf("links\n got %+v\nwant %+v", got.Links, c.links)
			}
			held := map[int64]int{}
			for _, l := range got.Held {
				held[l.CreditID] = l.Balance
			}
			if !maps.Equal(held, c.held) {
				t.Errorf("held = %v, want %v", held, c.held)
			}
			if !maps.Equal(got.Short, c.short) {
				t.Errorf("short = %v, want %v", got.Short, c.short)
			}
		})
	}
}

func TestEarnTrailRefusesBadInput(t *testing.T) {
	if _, err := ledger.RuleVersion(9).EarnTrail(nil); !errors.Is(err, ledger.ErrRuleVersion) {
		t.Errorf("version 9: %v", err)
	}
	if _, err := ledger.SponsorFirst.EarnTrail([]ledger.TrailEntry{{ID: 1, Type: ledger.TypeEarn}}); !errors.Is(err, ledger.ErrDrawAmount) {
		t.Errorf("zero amount: %v", err)
	}
}

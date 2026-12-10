package ledger_test

import (
	"context"
	"errors"
	"maps"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
)

// TestDecideReturn is spec req. 3, 5 and 6: the first skip that applies, else min(migration,
// balance) LAK at 10 LAK a point rounded up.
func TestDecideReturn(t *testing.T) {
	deadline := time.Date(2027, 6, 16, 17, 0, 0, 0, time.UTC) // 2027-06-17 00:00 Lao
	before, at := deadline.Add(-time.Second), deadline
	due := func(f ledger.ReturnFacts) ledger.ReturnFacts { f.UserID = "u1"; return f }
	cases := []struct {
		name                       string
		f                          ledger.ReturnFacts
		skip                       string
		returned, points, rounding int64
	}{
		{"never a creator: all of it", due(ledger.ReturnFacts{MigrationLAK: 12_345, BalanceLAK: 12_345}), "", 12_345, 1_235, 5},
		{"whole points: no rounding", due(ledger.ReturnFacts{MigrationLAK: 50_000, BalanceLAK: 50_000}), "", 50_000, 5_000, 0},
		{"one LAK is one point", due(ledger.ReturnFacts{MigrationLAK: 1, BalanceLAK: 1}), "", 1, 1, 9},
		{"a deduction lowers it to the balance", due(ledger.ReturnFacts{MigrationLAK: 50_000, BalanceLAK: 30_001}), "", 30_001, 3_001, 9},
		{"earned view cash stays cash", due(ledger.ReturnFacts{MigrationLAK: 50_000, BalanceLAK: 80_000}), "", 50_000, 5_000, 0},
		{"payout-ready only at the deadline: too late", due(ledger.ReturnFacts{MigrationLAK: 100, BalanceLAK: 100, PayoutReadyFirstAt: &at}), "", 100, 10, 0},
		{"payout-ready before the deadline", ledger.ReturnFacts{MigrationLAK: 100, BalanceLAK: 100, PayoutReadyFirstAt: &before}, ledger.SkipQualified, 0, 0, 0},
		{"already returned", ledger.ReturnFacts{MigrationLAK: 100, BalanceLAK: 0, Returned: true}, ledger.SkipReturned, 0, 0, 0},
		{"banned", ledger.ReturnFacts{MigrationLAK: 100, BalanceLAK: 100, Banned: true}, ledger.SkipBanned, 0, 0, 0},
		{"deletion pending", ledger.ReturnFacts{MigrationLAK: 100, BalanceLAK: 100, Deleting: true}, ledger.SkipDeleted, 0, 0, 0},
		{"open hold", ledger.ReturnFacts{MigrationLAK: 100, BalanceLAK: 100, Held: true}, ledger.SkipHeld, 0, 0, 0},
		{"open payout line", ledger.ReturnFacts{MigrationLAK: 100, BalanceLAK: 100, OpenLine: true}, ledger.SkipOpenLine, 0, 0, 0},
		{"balance 0", ledger.ReturnFacts{MigrationLAK: 100, BalanceLAK: 0}, ledger.SkipNothingOwed, 0, 0, 0},
		{"balance below 0", ledger.ReturnFacts{MigrationLAK: 100, BalanceLAK: -5}, ledger.SkipNothingOwed, 0, 0, 0},
		{"no migration row", ledger.ReturnFacts{}, ledger.SkipNothingOwed, 0, 0, 0},
		{"returned beats qualified and banned", ledger.ReturnFacts{MigrationLAK: 100, Returned: true, Banned: true, PayoutReadyFirstAt: &before}, ledger.SkipReturned, 0, 0, 0},
		{"qualified beats banned", ledger.ReturnFacts{MigrationLAK: 100, BalanceLAK: 100, Banned: true, PayoutReadyFirstAt: &before}, ledger.SkipQualified, 0, 0, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, skip, err := ledger.DecideReturn(c.f, deadline)
			if err != nil || skip != c.skip {
				t.Fatalf("skip %q (%v), want %q", skip, err, c.skip)
			}
			if got.ReturnedLAK != c.returned || got.Points != c.points || got.RoundingLAK() != c.rounding {
				t.Errorf("returned %d LAK, %d points, rounding %d; want %d, %d, %d", got.ReturnedLAK, got.Points, got.RoundingLAK(),
					c.returned, c.points, c.rounding)
			}
			if c.skip == "" && got.UserID != "u1" {
				t.Errorf("user %q", got.UserID)
			}
		})
	}
	big := int64(math.MaxInt32)*10 + 1
	if _, _, err := ledger.DecideReturn(ledger.ReturnFacts{MigrationLAK: big, BalanceLAK: big}, deadline); err == nil {
		t.Error("points above the ledger's integer: want error")
	}
}

// memReturns is the ReturnRepo side over memRepo: the users' cash facts, the to_points rows and
// the records, rolled back with the ledger when the transaction fails.
type memReturns struct {
	*memRepo
	facts    map[string]ledger.ReturnFacts // as stored, before any return
	changed  map[string]ledger.ReturnFacts // what the read under the lock sees instead (a change since the list)
	toPoints map[string]int64
	records  []ledger.CashReturnRecord
	locked   []string
}

func newMemReturns(facts ...ledger.ReturnFacts) *memReturns {
	r := &memReturns{memRepo: newMemRepo(), facts: map[string]ledger.ReturnFacts{}, changed: map[string]ledger.ReturnFacts{},
		toPoints: map[string]int64{}}
	for _, f := range facts {
		r.facts[f.UserID] = f
	}
	return r
}

func (r *memReturns) now(f ledger.ReturnFacts) ledger.ReturnFacts {
	lak, ok := r.toPoints[f.UserID]
	f.Returned = ok
	f.BalanceLAK -= lak
	return f
}

func (r *memReturns) MigratedCash(context.Context) ([]ledger.ReturnFacts, error) {
	var out []ledger.ReturnFacts
	for _, u := range slices.Sorted(maps.Keys(r.facts)) {
		out = append(out, r.now(r.facts[u]))
	}
	return out, r.fail("MigratedCash")
}

func (r *memReturns) InReturnTx(ctx context.Context, fn func(ledger.ReturnTx) error) error {
	toPoints, records := maps.Clone(r.toPoints), slices.Clone(r.records)
	err := r.InTx(ctx, func(ledger.Tx) error { return fn(r) })
	if err != nil {
		r.toPoints, r.records = toPoints, records
	}
	return err
}

func (r *memReturns) CashReturnStates(context.Context) ([]ledger.CashReturnState, error) {
	var out []ledger.CashReturnState
	for _, u := range slices.Sorted(maps.Keys(r.toPoints)) {
		s := ledger.CashReturnState{UserID: u, MigrationLAK: r.facts[u].MigrationLAK, ReturnedLAK: r.toPoints[u]}
		for _, e := range r.entries {
			if e.UserID == u && e.SourceType == ledger.SourceMigratedCash {
				s.Points += int64(e.Amount)
			}
		}
		for _, rec := range r.records {
			if rec.UserID == u {
				s.Recorded, s.Record = true, rec.CashReturn
			}
		}
		out = append(out, s)
	}
	return out, r.fail("CashReturnStates")
}

func (r *memReturns) EnsureLocked(_ context.Context, userID string, _ time.Time) error {
	r.locked = append(r.locked, userID)
	return r.fail("EnsureLocked")
}

func (r *memReturns) MigratedCashOf(_ context.Context, userID string) (ledger.ReturnFacts, error) {
	f, ok := r.changed[userID]
	if !ok {
		f = r.facts[userID]
	}
	return r.now(f), r.fail("MigratedCashOf")
}

func (r *memReturns) InsertToPoints(_ context.Context, userID string, returnedLAK int64, _ time.Time) (int64, bool, error) {
	if _, ok := r.toPoints[userID]; ok {
		return 0, false, nil
	}
	r.toPoints[userID] = returnedLAK
	return int64(len(r.toPoints)), true, r.fail("InsertToPoints")
}

func (r *memReturns) InsertCashReturn(_ context.Context, rec ledger.CashReturnRecord) error {
	r.records = append(r.records, rec)
	return r.fail("InsertCashReturn")
}

var (
	returnLaunch   = time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	returnDeadline = laoAt(2027, time.June, 17, 0)
	returnNow      = laoAt(2027, time.June, 24, 10)
)

func returner(r *memReturns, now time.Time) *ledger.Returner {
	return ledger.NewReturner(r, func() time.Time { return now })
}

func returnOpts(apply bool) ledger.ReturnOptions {
	return ledger.ReturnOptions{LaunchDay: returnLaunch, Deadline: returnDeadline, Apply: apply}
}

// TestReturnerRun: the dry run writes nothing; apply waits for the deadline + 7 days, then writes
// one entry, one to_points row and one record per due user under the creators lock, re-deciding
// each under that lock; a re-run returns nobody twice.
func TestReturnerRun(t *testing.T) {
	ctx := context.Background()
	r := newMemReturns(
		ledger.ReturnFacts{UserID: "ann", MigrationLAK: 12_345, BalanceLAK: 12_345},
		ledger.ReturnFacts{UserID: "bob", MigrationLAK: 50_000, BalanceLAK: 80_000},
		ledger.ReturnFacts{UserID: "eve", MigrationLAK: 7_000, BalanceLAK: 7_000},
		ledger.ReturnFacts{UserID: "gus", MigrationLAK: 7_000, BalanceLAK: 7_000, Held: true},
	)
	seedWallet(r.memRepo, "ann", 40, laoAt(2027, time.January, 10, 10))
	r.changed["eve"] = ledger.ReturnFacts{UserID: "eve", MigrationLAK: 7_000, BalanceLAK: 7_000, Banned: true}

	dry, err := returner(r, returnNow).Run(ctx, returnOpts(false))
	if err != nil {
		t.Fatal(err)
	}
	if lak, points, rounding := dry.Totals(); len(dry.Due) != 3 || lak != 69_345 || points != 6_935 || rounding != 5 ||
		dry.Skipped[ledger.SkipHeld] != 1 || len(r.entries) != 1 || len(r.toPoints) != 0 || len(r.locked) != 0 {
		t.Fatalf("dry run: due %v (%d LAK, %d points, %d rounding), skipped %v; wrote %d entries, %d rows, locked %v",
			dry.Due, lak, points, rounding, dry.Skipped, len(r.entries)-1, len(r.toPoints), r.locked)
	}
	if !dry.ApplyFrom.Equal(laoAt(2027, time.June, 24, 0)) {
		t.Errorf("apply from %v", dry.ApplyFrom)
	}

	if _, err := returner(r, laoAt(2027, time.June, 23, 23)).Run(ctx, returnOpts(true)); !errors.Is(err, ledger.ErrReturnTooEarly) {
		t.Fatalf("apply before the deadline + 7 days: err = %v", err)
	}

	run, err := returner(r, returnNow).Run(ctx, returnOpts(true))
	if err != nil {
		t.Fatal(err)
	}
	if lak, points, _ := run.Totals(); len(run.Due) != 2 || lak != 62_345 || points != 6_235 || run.Skipped[ledger.SkipBanned] != 1 {
		t.Fatalf("apply: returned %v (%d LAK, %d points), skipped %v", run.Due, lak, points, run.Skipped)
	}
	if got := strings.Join(r.locked, ","); got != "ann,bob,eve" {
		t.Errorf("locked %s, want each due user before its write", got)
	}
	ann := r.entries[len(r.entries)-2]
	if ann.RuleKey != "migrated_cash:ann:earn:ann:1" || ann.Amount != 1_235 || ann.Type != ledger.TypeEarn || ann.Category != ledger.CategoryAdmin ||
		ann.SourceType != "migrated_cash" || ann.Reason != "migrated_cash_points" || ann.SpendableAfter != nil || ann.FundedBy != ledger.FundedTripbuddy {
		t.Errorf("ann's entry %+v", ann)
	}
	if w := r.wallets["ann"]; w.Balance != 1_275 || !w.LastActivityAt.Equal(returnNow) {
		t.Errorf("ann's wallet %+v", w)
	}
	if got := r.toPoints; got["ann"] != 12_345 || got["bob"] != 50_000 || len(got) != 2 {
		t.Errorf("to_points rows %v", got)
	}
	if rec := r.records[0]; rec.UserID != "ann" || rec.Points != 1_235 || rec.EntryID == 0 || rec.CreatorEarningID == 0 ||
		!rec.LaunchDay.Equal(returnLaunch) || !rec.Deadline.Equal(returnDeadline) || !rec.ReturnedAt.Equal(returnNow) {
		t.Errorf("ann's record %+v", rec)
	}

	again, err := returner(r, returnNow).Run(ctx, returnOpts(true))
	if err != nil || len(again.Due) != 0 || again.Skipped[ledger.SkipReturned] != 2 || len(r.records) != 2 {
		t.Errorf("re-run: %v, due %v, skipped %v, %d records", err, again.Due, again.Skipped, len(r.records))
	}
}

// A key of the return that exists without its partner stops the run and writes nothing for the
// user; any record that disagrees with its rows fails the run.
func TestReturnerRefusesStrayRows(t *testing.T) {
	ctx := context.Background()
	stray := newMemReturns(ledger.ReturnFacts{UserID: "ann", MigrationLAK: 100, BalanceLAK: 100})
	stray.entries = append(stray.entries, ledger.NewEntry{UserID: "ann", Type: ledger.TypeEarn, Amount: 10, RuleKey: ledger.MigratedCashRuleKey("ann")})
	if _, err := returner(stray, returnNow).Run(ctx, returnOpts(true)); err == nil || !strings.Contains(err.Error(), "without a to_points row") {
		t.Errorf("entry without a to_points row: err = %v", err)
	}
	if len(stray.toPoints) != 0 || len(stray.records) != 0 {
		t.Errorf("wrote %v, %v", stray.toPoints, stray.records)
	}

	lone := newMemReturns(ledger.ReturnFacts{UserID: "ann", MigrationLAK: 100, BalanceLAK: 100})
	lone.toPoints["ann"] = 100
	run, err := returner(lone, returnNow).Run(ctx, returnOpts(false))
	if !errors.Is(err, ledger.ErrReturnMismatch) || len(run.Mismatches) != 1 || run.Mismatches[0].Problem != "to_points row or migrated_cash entry without a record" {
		t.Errorf("to_points row without a record: %v %+v", err, run.Mismatches)
	}

	wrong := newMemReturns(ledger.ReturnFacts{UserID: "ann", MigrationLAK: 100, BalanceLAK: 100})
	if _, err := returner(wrong, returnNow).Run(ctx, returnOpts(true)); err != nil {
		t.Fatal(err)
	}
	wrong.facts["ann"] = ledger.ReturnFacts{UserID: "ann", MigrationLAK: 200, BalanceLAK: 200}
	run, err = returner(wrong, returnNow).Run(ctx, returnOpts(false))
	if !errors.Is(err, ledger.ErrReturnMismatch) || len(run.Mismatches) != 1 || !strings.Contains(run.Mismatches[0].Problem, "record migration 100") {
		t.Errorf("record against another migration row: %v %+v", err, run.Mismatches)
	}

	for _, method := range []string{"MigratedCash", "EnsureLocked", "MigratedCashOf", "InsertToPoints", "InsertCashReturn", "CashReturnStates"} {
		f := newMemReturns(ledger.ReturnFacts{UserID: "ann", MigrationLAK: 100, BalanceLAK: 100})
		f.failOn = method
		if _, err := returner(f, returnNow).Run(ctx, returnOpts(true)); !errors.Is(err, errFail) {
			t.Errorf("%s fails: err = %v", method, err)
		}
		if method != "CashReturnStates" && (len(f.records) != 0 || len(f.entries) != 0) {
			t.Errorf("%s fails: kept %d records, %d entries", method, len(f.records), len(f.entries))
		}
	}
}

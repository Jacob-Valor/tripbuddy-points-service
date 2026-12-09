package pgrepo_test

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo"
)

// shadowOn turns the database's ledger.funder_shadow on for the test and off again after it (the
// package's tests run one at a time on the shared database). Like the runbook it clears
// funder_accounts first: 00022 refuses turning the switch on over accounts from an earlier period.
func shadowOn(t *testing.T) {
	t.Helper()
	set := func(off bool) error {
		_, err := pool.Exec(context.Background(), `UPDATE kill_switches SET off = $1 WHERE key = $2`, off, ledger.ShadowSwitchKey)
		return err
	}
	if _, err := pool.Exec(context.Background(), `DELETE FROM funder_accounts`); err != nil {
		t.Fatal(err)
	}
	if err := set(false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := set(true); err != nil {
			t.Error(err)
		}
	})
}

func shadowService(now time.Time) *ledger.Service { return service(now) }

type funderRow struct {
	funder  string
	day     string
	balance int
}

func funderRows(t *testing.T, userID string) []funderRow {
	t.Helper()
	rows, err := pool.Query(context.Background(),
		`SELECT funder, lao_day::text, balance FROM funder_accounts WHERE user_id = $1 ORDER BY funder, lao_day`, userID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []funderRow
	for rows.Next() {
		var r funderRow
		if err := rows.Scan(&r.funder, &r.day, &r.balance); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

func postEntry(t *testing.T, svc *ledger.Service, e ledger.NewEntry) ledger.Posted {
	t.Helper()
	var p ledger.Posted
	err := pgrepo.New(pool).InTx(context.Background(), func(tx ledger.Tx) error {
		var err error
		p, err = svc.PostEntry(context.Background(), tx, e)
		return err
	})
	if err != nil {
		t.Fatalf("PostEntry(%s): %v", e.RuleKey, err)
	}
	return p
}

func spendEntry(userID, key string, amount int) ledger.NewEntry {
	return ledger.NewEntry{UserID: userID, Type: ledger.TypeSpend, Amount: -amount, RuleKey: key, FundedBy: ledger.FundedTripbuddy,
		Reason: "Voucher", SourceType: "voucher", SourceID: key}
}

func funderMismatch(t *testing.T, userID string) *ledger.FunderMismatch {
	t.Helper()
	sum, err := ledger.ReconcileFunders(context.Background(), pgrepo.New(pool), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range sum.Mismatches {
		if m.UserID == userID {
			return &m
		}
	}
	return nil
}

// TestFunderShadowOffWritesNothing: with the migration's default (switch off) an earn is booked as
// before and no funder account is written.
func TestFunderShadowOffWritesNothing(t *testing.T) {
	requireDB(t)
	u := user(t)
	svc := service(t0) // the database's switches: ledger.funder_shadow seeded off by 00021
	if res := send(t, svc, u, post{eventID: "e1", postID: "p1", at: t0}); res.Amount <= 0 {
		t.Fatalf("earn not paid: %+v", res)
	}
	if rows := funderRows(t, u); len(rows) != 0 {
		t.Fatalf("switch off wrote funder accounts: %+v", rows)
	}
	if rows := moveRows(t, u); len(rows) != 0 {
		t.Fatalf("switch off wrote entry moves: %+v", rows)
	}
}

// TestFunderShadowMoves: switch on, an earn from TripBuddy and one from a sponsor, a spend paid
// sponsor first, a retried spend paying nothing twice, a take-back clamped at 0; funder accounts
// add up to the wallet after every step.
func TestFunderShadowMoves(t *testing.T) {
	requireDB(t)
	shadowOn(t)
	u := user(t)
	svc := shadowService(t0)

	res := send(t, svc, u, post{eventID: "e1", postID: "p1", at: t0})
	earned := res.Amount
	if earned <= 0 {
		t.Fatalf("earn not paid: %+v", res)
	}
	sponsor := postEntry(t, svc, ledger.NewEntry{UserID: u, Type: ledger.TypeEarn, Category: earn.CategoryPlay, Amount: 20,
		RuleKey: u + ":game:1", FundedBy: "sponsor:s_cola", Reason: "Sponsor game", SourceType: "game", SourceID: "g1"})
	if sponsor.Amount != 20 || sponsor.Duplicate {
		t.Fatalf("sponsor earn: %+v", sponsor)
	}
	day := earn.LaoDay(t0).Format(time.DateOnly)
	want := []funderRow{{"sponsor:s_cola", day, 20}, {"tripbuddy", day, earned}}
	if got := funderRows(t, u); len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("after earns: %+v, want %+v", got, want)
	}

	// Eight days later the post's 7-day lock is over; a spend of 20 + 1 goes sponsor first.
	later := shadowService(t0.Add(8 * 24 * time.Hour))
	spend := postEntry(t, later, spendEntry(u, u+":voucher:1", 21))
	if spend.Amount != -21 {
		t.Fatalf("spend: %+v", spend)
	}
	want = []funderRow{{"sponsor:s_cola", day, 0}, {"tripbuddy", day, earned - 1}}
	if got := funderRows(t, u); got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("after spend: %+v, want %+v", got, want)
	}
	// Money rule 3: the same rule_key again moves nothing, in A or in the shadow.
	if again := postEntry(t, later, spendEntry(u, u+":voucher:1", 21)); !again.Duplicate {
		t.Fatalf("retried spend: %+v", again)
	}
	if got := funderRows(t, u); got[1].balance != earned-1 {
		t.Fatalf("retry moved funder accounts: %+v", got)
	}
	if m := funderMismatch(t, u); m != nil {
		t.Fatalf("funder accounts disagree after spend: %+v", m)
	}

	// Take-back larger than the balance: clamped at 0 in A and in the shadow.
	tb := postEntry(t, later, ledger.NewEntry{UserID: u, Type: ledger.TypeTakeBack, Amount: -(earned + 50),
		RuleKey: u + ":fraud:1", FundedBy: ledger.FundedTripbuddy, Reason: "Fraud", SourceType: "fraud", SourceID: "f1"})
	if tb.Amount != -(earned-1) || tb.WrittenOff != 51 {
		t.Fatalf("take-back: %+v, want amount %d written off 51", tb, -(earned - 1))
	}
	// A retry finds the first posting: no second entry, no second write-off.
	again := postEntry(t, later, ledger.NewEntry{UserID: u, Type: ledger.TypeTakeBack, Amount: -(earned + 50),
		RuleKey: u + ":fraud:1", FundedBy: ledger.FundedTripbuddy, Reason: "Fraud", SourceType: "fraud", SourceID: "f1"})
	if !again.Duplicate || again.Amount != tb.Amount || again.WrittenOff != 51 {
		t.Fatalf("retried take-back: %+v", again)
	}
	if n := countRows(t, `SELECT count(*) FROM fraud_write_offs WHERE user_id = $1`, u); n != 1 {
		t.Fatalf("write-offs = %d, want 1", n)
	}
	for _, r := range funderRows(t, u) {
		if r.balance != 0 {
			t.Fatalf("after take-back: %+v", funderRows(t, u))
		}
	}
	if w := wallet(t, later, u); w.Balance != 0 {
		t.Fatalf("wallet after take-back: %+v", w)
	}
	if m := funderMismatch(t, u); m != nil {
		t.Fatalf("funder accounts disagree after take-back: %+v", m)
	}
	if n := countRows(t, `SELECT count(*) FROM funder_shadow_gaps WHERE user_id = $1`, u); n != 0 {
		t.Fatalf("%d gaps recorded for a shadow that kept up", n)
	}
}

// TestFunderShadowOpensAndRecordsShortfall: a user with points from before the switch gets them as
// one TripBuddy account on first touch; a debit the accounts cannot cover is booked in A and the
// shortfall recorded, never a negative balance or a refused write.
func TestFunderShadowOpensAndRecordsShortfall(t *testing.T) {
	requireDB(t)
	u := user(t)
	earned := send(t, service(t0), u, post{eventID: "e1", postID: "p1", at: t0}).Amount // switch off
	shadowOn(t)
	svc := shadowService(t0.Add(time.Hour))
	admin := postEntry(t, svc, ledger.NewEntry{UserID: u, Type: ledger.TypeAdmin, Category: ledger.CategoryAdmin, Amount: -1,
		RuleKey: u + ":adj:1", FundedBy: ledger.FundedTripbuddy, Reason: "Correction", SourceType: ledger.SourceAdjustment, SourceID: "a1"})
	if admin.Amount != -1 {
		t.Fatalf("admin debit: %+v", admin)
	}
	if got := funderRows(t, u); len(got) != 1 || got[0].funder != "tripbuddy" || got[0].balance != earned-1 {
		t.Fatalf("opening account: %+v, want tripbuddy %d", got, earned-1)
	}
	if m := funderMismatch(t, u); m != nil {
		t.Fatalf("opened accounts disagree: %+v", m)
	}

	// Shadow behind A: drop the funder account to 0 behind the service's back.
	if _, err := pool.Exec(context.Background(), `UPDATE funder_accounts SET balance = 0 WHERE user_id = $1`, u); err != nil {
		t.Fatal(err)
	}
	tb := postEntry(t, svc, ledger.NewEntry{UserID: u, Type: ledger.TypeTakeBack, Amount: -2,
		RuleKey: u + ":fraud:1", FundedBy: ledger.FundedTripbuddy, Reason: "Fraud", SourceType: "fraud", SourceID: "f1"})
	if tb.Amount != -2 {
		t.Fatalf("A's take-back must not depend on the shadow: %+v", tb)
	}
	if n := countRows(t, `SELECT count(*) FROM funder_shadow_gaps WHERE user_id = $1 AND reason = 'short' AND missing = 2`, u); n != 1 {
		t.Fatalf("short gap rows = %d, want 1", n)
	}
	if m := funderMismatch(t, u); m == nil || m.WalletBalance != earned-3 || m.FunderBalance != 0 {
		t.Fatalf("reconcile must report the shadow behind A: %+v", m)
	}
}

// TestTakeBackRetryWritesOffOnce: take-back 100 with a balance of 30 books 30 and writes off 70;
// the retry is a duplicate. A take-back clamped to nothing (balance 0) is recognised on retry too.
func TestTakeBackRetryWritesOffOnce(t *testing.T) {
	requireDB(t)
	u := user(t)
	svc := service(t0)
	postEntry(t, svc, ledger.NewEntry{UserID: u, Type: ledger.TypeAdmin, Category: ledger.CategoryAdmin, Amount: 30,
		RuleKey: u + ":adj:1", FundedBy: ledger.FundedTripbuddy, Reason: "Correction", SourceType: ledger.SourceAdjustment, SourceID: "a1"})
	tb := func(key string) ledger.Posted {
		return postEntry(t, svc, ledger.NewEntry{UserID: u, Type: ledger.TypeTakeBack, Amount: -100, RuleKey: key,
			FundedBy: ledger.FundedTripbuddy, Reason: "Fraud", SourceType: "fraud", SourceID: key})
	}
	if p := tb(u + ":fraud:1"); p.Duplicate || p.Amount != -30 || p.WrittenOff != 70 {
		t.Fatalf("take-back: %+v", p)
	}
	if p := tb(u + ":fraud:1"); !p.Duplicate || p.Amount != -30 || p.WrittenOff != 70 {
		t.Fatalf("retry: %+v", p)
	}
	if p := tb(u + ":fraud:2"); p.Duplicate || p.Amount != 0 || p.WrittenOff != 100 {
		t.Fatalf("clamped to nothing: %+v", p)
	}
	if p := tb(u + ":fraud:2"); !p.Duplicate || p.WrittenOff != 100 {
		t.Fatalf("retry of clamped to nothing: %+v", p)
	}
	if n := countRows(t, `SELECT COALESCE(sum(amount), 0) FROM fraud_write_offs WHERE user_id = $1`, u); n != 170 {
		t.Fatalf("written off %d, want 170", n)
	}
}

// TestFunderShadowOpeningIsNotLockedBySameDayEarn: the first shadow write is a post earn on the
// day the user already earned; the old balance opens spendable on OpeningDay, so a spend of it
// within 7 days records no locked gap.
func TestFunderShadowOpeningIsNotLockedBySameDayEarn(t *testing.T) {
	requireDB(t)
	u := user(t)
	old := send(t, service(t0), u, post{eventID: "e1", postID: "p1", at: t0}).Amount // switch off
	// The first post's own lock is over a week later; the new post earns that day.
	at := t0.Add(8 * 24 * time.Hour)
	shadowOn(t)
	svc := shadowService(at)
	if res := send(t, svc, u, post{eventID: "e2", postID: "p2", at: at}); res.Amount <= 0 {
		t.Fatalf("second earn not paid: %+v", res)
	}
	got := funderRows(t, u)
	if len(got) != 2 || got[0].day != ledger.OpeningDay.Format(time.DateOnly) || got[0].balance != old {
		t.Fatalf("funder accounts: %+v", got)
	}
	if p := postEntry(t, svc, spendEntry(u, u+":voucher:1", old)); p.Amount != -old {
		t.Fatalf("spend: %+v", p)
	}
	if n := countRows(t, `SELECT count(*) FROM funder_shadow_gaps WHERE user_id = $1`, u); n != 0 {
		t.Fatalf("%d gaps, want none", n)
	}
	if m := funderMismatch(t, u); m != nil {
		t.Fatalf("mismatch: %+v", m)
	}
}

// TestFunderAdapterRefusesBadWrites: the funder adapter's refusals each fail the whole write
// transaction instead of writing something wrong: a debit of an account that does not exist, a
// debit below 0 (the balance CHECK), and amounts that do not fit an integer column.
func TestFunderAdapterRefusesBadWrites(t *testing.T) {
	requireDB(t)
	ctx := context.Background()
	u := user(t)
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	inTx := func(fn func(tx ledger.Tx) error) error {
		return pgrepo.New(pool).InTx(ctx, fn)
	}
	if err := inTx(func(tx ledger.Tx) error {
		return tx.CreditFunder(ctx, u, ledger.FunderBalance{Funder: ledger.FundedTripbuddy, LaoDay: day, Balance: 5})
	}); err != nil {
		t.Fatal(err)
	}
	tooBig := math.MaxInt32 + 1
	for name, write := range map[string]func(tx ledger.Tx) error{
		"debit of a missing account": func(tx ledger.Tx) error {
			return tx.DebitFunder(ctx, u, ledger.Draw{Funder: "sponsor:s_none", LaoDay: day, Amount: 1})
		},
		"debit below 0": func(tx ledger.Tx) error {
			return tx.DebitFunder(ctx, u, ledger.Draw{Funder: ledger.FundedTripbuddy, LaoDay: day, Amount: 6})
		},
		"debit over int4": func(tx ledger.Tx) error {
			return tx.DebitFunder(ctx, u, ledger.Draw{Funder: ledger.FundedTripbuddy, LaoDay: day, Amount: tooBig})
		},
		"credit over int4": func(tx ledger.Tx) error {
			return tx.CreditFunder(ctx, u, ledger.FunderBalance{Funder: ledger.FundedTripbuddy, LaoDay: day, Balance: tooBig})
		},
		"gap over int4": func(tx ledger.Tx) error {
			return tx.InsertShadowGap(ctx, ledger.ShadowGap{EntryID: 1, UserID: u, Reason: ledger.GapShort, Missing: tooBig})
		},
		"write-off over int4": func(tx ledger.Tx) error {
			return tx.InsertWriteOff(ctx, ledger.WriteOff{UserID: u, Source: u + ":take_back:1", Amount: tooBig, Reason: "Take-back"})
		},
	} {
		// A credit to another day's account first proves the refusal rolls back the transaction it is in.
		err := inTx(func(tx ledger.Tx) error {
			if err := tx.CreditFunder(ctx, u, ledger.FunderBalance{Funder: ledger.FundedTripbuddy, LaoDay: day.AddDate(0, 0, 1), Balance: 100}); err != nil {
				return err
			}
			return write(tx)
		})
		if err == nil {
			t.Errorf("%s: accepted", name)
		}
		if rows := funderRows(t, u); len(rows) != 1 || rows[0].balance != 5 {
			t.Errorf("%s: funder accounts %+v, want the 5 points only", name, rows)
		}
	}
	if n := countRows(t, `SELECT count(*) FROM fraud_write_offs WHERE user_id = $1`, u); n != 0 {
		t.Errorf("write-offs written: %d", n)
	}
}

// funderSum is the user's funder accounts total and wallet balance.
func funderSum(t *testing.T, userID string) (funders, wallet int) {
	t.Helper()
	if err := pool.QueryRow(context.Background(), `SELECT
		(SELECT coalesce(sum(balance), 0) FROM funder_accounts WHERE user_id = $1),
		(SELECT coalesce(sum(balance), 0) FROM wallets WHERE user_id = $1)`, userID).Scan(&funders, &wallet); err != nil {
		t.Fatal(err)
	}
	return funders, wallet
}

// TestWalletImportMovesFunderShadow: switch on, a user who already has funder accounts is
// imported; the import credits them like any earn, so they still add up to the wallet and
// reconcile finds nothing. A re-run is already applied and moves nothing twice.
func TestWalletImportMovesFunderShadow(t *testing.T) {
	requireDB(t)
	shadowOn(t)
	ctx := context.Background()
	u := user(t)
	if res := send(t, shadowService(t0), u, post{eventID: "e1", postID: "p1", at: t0}); res.Amount <= 0 {
		t.Fatalf("earn not paid: %+v", res)
	}
	mig := ledger.NewMigrator(pgrepo.New(pool), func() time.Time { return migratedAt })
	w := plan(t, ledger.OldWallet{UserID: u, OldBalance: 100, CreatorPoints: 30, CreatorLAK: 2500})
	for run, want := range []bool{true, false} {
		if ok, err := mig.Apply(ctx, w); ok != want || err != nil {
			t.Fatalf("run %d: apply = %v, %v", run, ok, err)
		}
		if f, b := funderSum(t, u); f != b {
			t.Fatalf("run %d: funder accounts %d, wallet %d", run, f, b)
		}
	}
	if m := funderMismatch(t, u); m != nil {
		t.Fatalf("reconcile: %+v", *m)
	}
	if m := moveMismatches(t, u); len(m) != 0 {
		t.Fatalf("funder accounts disagree with their moves: %+v", m)
	}
	day := earn.LaoDay(migratedAt).Format(time.DateOnly)
	var imported int
	for _, r := range funderRows(t, u) {
		if r.funder == ledger.FundedTripbuddy && r.day == day {
			imported = r.balance
		}
	}
	if imported != int(w.NewPoints) {
		t.Fatalf("imported day account %d, want %d: %+v", imported, w.NewPoints, funderRows(t, u))
	}
}

// TestWalletImportShadowOffWritesNothing: with the switch off the import writes no funder account.
func TestWalletImportShadowOffWritesNothing(t *testing.T) {
	requireDB(t)
	u := user(t)
	mig := ledger.NewMigrator(pgrepo.New(pool), func() time.Time { return migratedAt })
	if ok, err := mig.Apply(context.Background(), plan(t, ledger.OldWallet{UserID: u, OldBalance: 100})); !ok || err != nil {
		t.Fatalf("apply = %v, %v", ok, err)
	}
	if rows := funderRows(t, u); len(rows) != 0 {
		t.Fatalf("switch off wrote funder accounts: %+v", rows)
	}
	if rows := moveRows(t, u); len(rows) != 0 {
		t.Fatalf("switch off wrote entry moves: %+v", rows)
	}
}

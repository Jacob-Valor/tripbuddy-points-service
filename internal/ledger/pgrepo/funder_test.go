package pgrepo_test

import (
	"context"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo"
)

// shadowSwitch reports only ledger.funder_shadow, on or off, so a test never flips the shared
// database's switch under another test.
type shadowSwitch bool

func (on shadowSwitch) Off(_ context.Context, keys ...string) ([]string, error) {
	var off []string
	for _, k := range keys {
		if k == ledger.ShadowSwitchKey && !bool(on) {
			off = append(off, k)
		}
	}
	return off, nil
}

func shadowService(now time.Time, on bool) *ledger.Service {
	return ledger.NewService(pgrepo.New(pool), shadowSwitch(on), earn.Default, func() time.Time { return now })
}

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
}

// TestFunderShadowMoves: switch on, an earn from TripBuddy and one from a sponsor, a spend paid
// sponsor first, a retried spend paying nothing twice, a take-back clamped at 0; funder accounts
// add up to the wallet after every step.
func TestFunderShadowMoves(t *testing.T) {
	requireDB(t)
	u := user(t)
	svc := shadowService(t0, true)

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
	later := shadowService(t0.Add(8*24*time.Hour), true)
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
	svc := shadowService(t0.Add(time.Hour), true)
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

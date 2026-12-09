package pgrepo_test

import (
	"context"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	ledgerpg "github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/report"
	"github.com/paperplanehq/tripbuddy-points-service/internal/report/pgrepo"
)

// postAt books e through the ledger with the funder shadow on, written at at.
func postAt(t *testing.T, at time.Time, e ledger.NewEntry) {
	t.Helper()
	svc := ledger.NewService(ledgerpg.New(owner), nil, earn.Default, func() time.Time { return at })
	err := ledgerpg.New(owner).InTx(context.Background(), func(tx ledger.Tx) error {
		_, err := svc.PostEntry(context.Background(), tx, e)
		return err
	})
	if err != nil {
		t.Fatalf("%s: %v", e.RuleKey, err)
	}
}

func moveEntry(user, typ, category, funder, key string, amount int) ledger.NewEntry {
	return ledger.NewEntry{UserID: user, Type: typ, Category: category, Amount: amount, RuleKey: key, FundedBy: funder,
		Reason: "test", SourceType: "test", SourceID: key}
}

// TestSponsorStatementOnPostgres: a known ledger written through the shadow, read as points_admin
// (the staff API's role). Two earns sit one second either side of 1 Nov 00:00 Vientiane
// (31 Oct 17:00 UTC) and two of 1 Dec 00:00; spends, take-backs, expiry and a refund fall inside
// November; another sponsor's points never show.
func TestSponsorStatementOnPostgres(t *testing.T) {
	scratch(t)
	ctx := context.Background()
	if _, err := owner.Exec(ctx, `UPDATE kill_switches SET off = false WHERE key = $1`, ledger.ShadowSwitchKey); err != nil {
		t.Fatal(err)
	}
	const cola, air = "sponsor:s_cola", "sponsor:s_air"
	novStart := time.Date(2026, 10, 31, 17, 0, 0, 0, time.UTC) // 1 Nov 00:00 Vientiane
	novEnd := time.Date(2026, 11, 30, 17, 0, 0, 0, time.UTC)   // 1 Dec 00:00 Vientiane
	mid := time.Date(2026, 11, 10, 3, 0, 0, 0, time.UTC)

	postAt(t, novStart.Add(-time.Second), moveEntry("u1", ledger.TypeEarn, earn.CategoryPlay, cola, "e1", 30)) // October
	postAt(t, novStart, moveEntry("u2", ledger.TypeEarn, earn.CategoryPlay, cola, "e2", 20))                   // November
	postAt(t, mid, moveEntry("u1", ledger.TypeEarn, earn.CategoryPlay, air, "e3", 50))
	postAt(t, mid, moveEntry("u2", ledger.TypeEarn, earn.CategoryPlay, ledger.FundedTripbuddy, "e4", 480))
	postAt(t, mid.Add(time.Hour), moveEntry("u2", ledger.TypeSpend, "", ledger.FundedTripbuddy, "s1", -500)) // S_cola 20, TripBuddy 480
	postAt(t, mid.Add(2*time.Hour), moveEntry("u1", ledger.TypeTakeBack, "", cola, "tb1", -5))
	postAt(t, mid.Add(3*time.Hour), moveEntry("u1", ledger.TypeExpiry, "", ledger.FundedTripbuddy, "x1", -75)) // S_cola 25, S_air 50
	postAt(t, mid.Add(4*time.Hour), moveEntry("u2", ledger.TypeRefund, "", cola, "rf1", 4))
	postAt(t, novEnd.Add(-time.Second), moveEntry("u3", ledger.TypeEarn, earn.CategoryPlay, cola, "e5", 7)) // November
	postAt(t, novEnd, moveEntry("u3", ledger.TypeEarn, earn.CategoryPlay, cola, "e6", 100))                 // December

	runAt := time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC) // December has ended in Vientiane
	statements := report.NewStatements(pgrepo.New(rolePool(t, "points_admin")), func() time.Time { return runAt })
	for month, want := range map[time.Time]report.Statement{
		time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC): {Given: 30, ClosingHeld: 30},
		time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC): {OpeningHeld: 30, Given: 27, Returned: 4, Redeemed: 20, Expired: 25, TakenBack: 5, ClosingHeld: 11},
		time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC): {OpeningHeld: 11, Given: 100, ClosingHeld: 111},
	} {
		got, err := statements.Sponsor(ctx, "s_cola", month)
		if err != nil {
			t.Fatalf("%s: %v", month.Format("2006-01"), err)
		}
		want.SponsorID, want.Month = "s_cola", month
		want.From, want.To = earn.LaoMonthBounds(month)
		if got != want {
			t.Errorf("%s: %+v\nwant %+v", month.Format("2006-01"), got, want)
		}
	}
	// Held at the latest month end is what the users' S_cola funder accounts hold now.
	var held int64
	if err := owner.QueryRow(ctx, `SELECT COALESCE(sum(balance), 0) FROM funder_accounts WHERE funder = $1`, cola).Scan(&held); err != nil {
		t.Fatal(err)
	}
	if held != 111 {
		t.Errorf("S_cola funder accounts hold %d, want the December closing 111", held)
	}
	if got, err := statements.Sponsor(ctx, "s_nobody", time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)); err != nil || got.ClosingHeld != 0 || got.Given != 0 {
		t.Errorf("sponsor without moves: %+v %v", got, err)
	}
}

package ledger_test

import (
	"context"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
)

// A spend A accepted that the shadow still sees as locked (one lock per Lao day) is booked in both,
// and logged as a locked gap rather than refused.
func TestShadowSpendOfLockedPointsIsLoggedNotRefused(t *testing.T) {
	ctx := context.Background()
	repo := newMemRepo()
	repo.shadow = true
	at := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	svc := ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return at })
	lock := at.Add(7 * 24 * time.Hour)
	post := func(e ledger.NewEntry) ledger.Posted {
		t.Helper()
		var p ledger.Posted
		if err := repo.InTx(ctx, func(tx ledger.Tx) error {
			var err error
			p, err = svc.PostEntry(ctx, tx, e)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return p
	}
	post(ledger.NewEntry{UserID: "noy", Type: ledger.TypeEarn, Category: earn.CategoryCreate, Amount: 10, RuleKey: "earn:1",
		FundedBy: ledger.FundedTripbuddy, SpendableAfter: &lock})
	if p := post(ledger.NewEntry{UserID: "noy", Type: ledger.TypeSpend, Amount: -4, RuleKey: "spend:1"}); p.Amount != -4 {
		t.Fatalf("spend: %+v", p)
	}
	if got := repo.funders["noy"]; len(got) != 1 || got[0].Balance != 6 {
		t.Fatalf("funder accounts: %+v", got)
	}
	if len(repo.gaps) != 1 || repo.gaps[0].Reason != ledger.GapLocked || repo.gaps[0].Missing != 4 {
		t.Fatalf("gaps: %+v", repo.gaps)
	}
}

// With the switch off no funder account is touched (the pre-0028 behaviour).
func TestShadowOffTouchesNoFunderAccount(t *testing.T) {
	ctx := context.Background()
	repo := newMemRepo()
	svc := ledger.NewService(repo, offSwitches{}, earn.Default, nil) // repo.shadow false: switch off
	err := repo.InTx(ctx, func(tx ledger.Tx) error {
		_, err := svc.ApplyAdjustment(ctx, tx, ledger.Adjustment{ID: "a1", UserID: "noy", Amount: 5, Reason: "Correction"})
		return err
	})
	if err != nil || len(repo.funders) != 0 || len(repo.moves) != 0 || repo.wallets["noy"].Balance != 5 {
		t.Fatalf("err %v, funders %+v, moves %+v, wallet %+v", err, repo.funders, repo.moves, repo.wallets["noy"])
	}
}

// A take-back of TripBuddy points takes TripBuddy first, not the spend order's sponsor first.
func TestShadowTakeBackTakesItsOwnFunderFirst(t *testing.T) {
	ctx := context.Background()
	repo := newMemRepo()
	repo.shadow = true
	svc := ledger.NewService(repo, offSwitches{}, earn.Default, nil)
	post := func(e ledger.NewEntry) {
		t.Helper()
		if err := repo.InTx(ctx, func(tx ledger.Tx) error { _, err := svc.PostEntry(ctx, tx, e); return err }); err != nil {
			t.Fatal(err)
		}
	}
	post(ledger.NewEntry{UserID: "noy", Type: ledger.TypeEarn, Category: earn.CategoryCreate, Amount: 10, RuleKey: "earn:1", FundedBy: ledger.FundedTripbuddy})
	post(ledger.NewEntry{UserID: "noy", Type: ledger.TypeEarn, Category: earn.CategoryPlay, Amount: 20, RuleKey: "earn:2", FundedBy: "sponsor:s_cola"})
	post(ledger.NewEntry{UserID: "noy", Type: ledger.TypeTakeBack, Amount: -12, RuleKey: "tb:1", FundedBy: ledger.FundedTripbuddy})
	by := map[string]int{}
	for _, b := range repo.funders["noy"] {
		by[b.Funder] += b.Balance
	}
	if by[ledger.FundedTripbuddy] != 0 || by["sponsor:s_cola"] != 18 {
		t.Fatalf("after take-back: %v, want tripbuddy 0, s_cola 18", by)
	}
}

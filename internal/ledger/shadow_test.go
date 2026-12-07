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
	svc := ledger.NewService(repo, offSwitches{ledger.ShadowSwitchKey: true}, earn.Default, nil)
	err := repo.InTx(ctx, func(tx ledger.Tx) error {
		_, err := svc.ApplyAdjustment(ctx, tx, ledger.Adjustment{ID: "a1", UserID: "noy", Amount: 5, Reason: "Correction"})
		return err
	})
	if err != nil || len(repo.funders) != 0 || repo.wallets["noy"].Balance != 5 {
		t.Fatalf("err %v, funders %+v, wallet %+v", err, repo.funders, repo.wallets["noy"])
	}
}

package ledger_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
)

func TestReconcile(t *testing.T) {
	ctx := context.Background()
	repo := newMemRepo()
	if sum, err := ledger.Reconcile(ctx, repo); err != nil || !sum.OK() || sum.BalanceMismatches+sum.ActivityMismatches != 0 {
		t.Fatalf("clean = %+v %v", sum, err)
	}

	t1 := time.Date(2026, 11, 23, 3, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Hour)
	same := t1
	repo.mismatches = []ledger.WalletMismatch{
		{UserID: "balance", WalletBalance: 15, LedgerBalance: 10, WalletLastActivityAt: &t1, LedgerLastActivityAt: &same},
		{UserID: "activity", WalletBalance: 10, LedgerBalance: 10, WalletLastActivityAt: &t1, LedgerLastActivityAt: &t2},
		{UserID: "no wallet activity", WalletBalance: 10, LedgerBalance: 10, LedgerLastActivityAt: &t2},
		{UserID: "both", WalletBalance: 5, LedgerBalance: 10, WalletLastActivityAt: &t2},
	}
	sum, err := ledger.Reconcile(ctx, repo)
	if err != nil || sum.OK() || len(sum.Mismatches) != 4 || sum.BalanceMismatches != 2 || sum.ActivityMismatches != 3 {
		t.Fatalf("summary = %+v %v", sum, err)
	}

	for _, method := range []string{"InSnapshot", "WalletMismatches"} {
		repo.failOn = method
		if _, err := ledger.Reconcile(ctx, repo); !errors.Is(err, errFail) {
			t.Errorf("%s failure: %v", method, err)
		}
	}
}

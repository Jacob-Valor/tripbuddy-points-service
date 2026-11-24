package ledger_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

var adjustedAt = time.Date(2026, 11, 23, 18, 30, 0, 0, time.UTC) // 01:30 on 24 Nov in Vientiane

// applyOne applies a in its own transaction on repo, with a fixed clock.
func applyOne(t *testing.T, repo *memRepo, a ledger.Adjustment) (ledger.Entry, error) {
	t.Helper()
	svc := ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return adjustedAt })
	return applyWith(t, repo, svc, a)
}

// applyWith applies a through svc in one transaction on repo.
func applyWith(t *testing.T, repo *memRepo, svc *ledger.Service, a ledger.Adjustment) (ledger.Entry, error) {
	t.Helper()
	var got ledger.Entry
	err := repo.InTx(context.Background(), func(tx ledger.Tx) error {
		var err error
		got, err = svc.ApplyAdjustment(context.Background(), tx, a)
		return err
	})
	return got, err
}

func TestAdjustmentCreditWritesAdminEntry(t *testing.T) {
	repo := newMemRepo()
	e, err := applyOne(t, repo, ledger.Adjustment{ID: "adj-1", UserID: "u1", Amount: 2000, Reason: "event prize", ApprovedBy: "staff-b", ApprovalID: "adj-1"})
	if err != nil {
		t.Fatal(err)
	}
	if e.ID != 1 || len(repo.entries) != 1 {
		t.Fatalf("entry = %+v, entries = %d", e, len(repo.entries))
	}
	got := repo.entries[0]
	want := ledger.NewEntry{UserID: "u1", Type: "admin", Category: "admin", Amount: 2000, RuleKey: "adjustment:adj-1",
		ActionDay: time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC), FundedBy: "tripbuddy", Reason: "event prize", SourceType: "adjustment",
		SourceID: "adj-1", ApprovalID: "adj-1", CreatedAt: adjustedAt}
	if got != want {
		t.Errorf("entry\n got %+v\nwant %+v", got, want)
	}
	w := repo.wallets["u1"]
	if w.Balance != 2000 || w.LastActivityAt == nil || !w.LastActivityAt.Equal(adjustedAt) {
		t.Errorf("wallet = %+v", w)
	}
}

func TestNegativeAdjustmentCannotGoBelowZero(t *testing.T) {
	repo := newMemRepo()
	repo.wallets["u1"] = ledger.Wallet{UserID: "u1", Balance: 50}
	_, err := applyOne(t, repo, ledger.Adjustment{ID: "adj-2", UserID: "u1", Amount: -51, Reason: "fraud", ApprovedBy: "b"})
	if be, ok := apperr.As(err); !ok || be.Code != "INSUFFICIENT_BALANCE" || be.Kind != apperr.Invalid {
		t.Fatalf("err = %v", err)
	}
	if len(repo.entries) != 0 || repo.wallets["u1"].Balance != 50 {
		t.Errorf("state changed: %+v %+v", repo.entries, repo.wallets["u1"])
	}

	if _, err := applyOne(t, repo, ledger.Adjustment{ID: "adj-3", UserID: "u1", Amount: -50, Reason: "fraud", ApprovedBy: "b"}); err != nil {
		t.Fatal(err)
	}
	w := repo.wallets["u1"]
	if w.Balance != 0 || w.LastActivityAt != nil {
		t.Errorf("debit wallet = %+v (a debit is not user activity)", w)
	}
}

func TestAdjustmentAppliedTwiceIsRefused(t *testing.T) {
	repo := newMemRepo()
	a := ledger.Adjustment{ID: "adj-4", UserID: "u1", Amount: 10, Reason: "r", ApprovedBy: "b"}
	if _, err := applyOne(t, repo, a); err != nil {
		t.Fatal(err)
	}
	_, err := applyOne(t, repo, a)
	if !errors.Is(err, ledger.ErrAlreadyApplied) {
		t.Fatalf("err = %v", err)
	}
	if repo.wallets["u1"].Balance != 10 {
		t.Errorf("balance = %d", repo.wallets["u1"].Balance)
	}
}

package ledger

import (
	"context"
	"time"
)

// WalletMismatch is a wallet whose cache disagrees with its ledger entries.
type WalletMismatch struct {
	UserID               string
	WalletBalance        int
	LedgerBalance        int
	WalletLastActivityAt *time.Time
	LedgerLastActivityAt *time.Time
}

// BalanceDiffers reports a balance mismatch (the cache must equal the sum of entries).
func (m WalletMismatch) BalanceDiffers() bool { return m.WalletBalance != m.LedgerBalance }

// ActivityDiffers reports a last_activity_at mismatch (latest created_at of activity entries).
func (m WalletMismatch) ActivityDiffers() bool {
	a, b := m.WalletLastActivityAt, m.LedgerLastActivityAt
	if a == nil || b == nil {
		return a != b
	}
	return !a.Equal(*b)
}

// Summary is the result of comparing every wallet with its entries.
type Summary struct {
	Mismatches         []WalletMismatch
	BalanceMismatches  int
	ActivityMismatches int
}

// OK reports that every wallet matches its ledger.
func (s Summary) OK() bool { return len(s.Mismatches) == 0 }

// Reconcile compares every wallet with its entries in one read-only snapshot (Spec B.2: the wallet
// is a cache rebuilt from the ledger).
func Reconcile(ctx context.Context, repo Repo) (Summary, error) {
	var sum Summary
	err := repo.InSnapshot(ctx, func(r Reader) error {
		var err error
		sum.Mismatches, err = r.WalletMismatches(ctx)
		return err
	})
	if err != nil {
		return Summary{}, err
	}
	for _, m := range sum.Mismatches {
		if m.BalanceDiffers() {
			sum.BalanceMismatches++
		}
		if m.ActivityDiffers() {
			sum.ActivityMismatches++
		}
	}
	return sum, nil
}

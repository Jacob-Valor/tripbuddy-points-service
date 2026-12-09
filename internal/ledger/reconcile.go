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

// FunderMismatch is a user whose funder accounts do not add up to the wallet (M4) or hold a
// negative balance (M2).
type FunderMismatch struct {
	UserID           string
	WalletBalance    int
	FunderBalance    int
	NegativeAccounts int
}

// MoveMismatch is a user funder account (user, funder; its Lao days together) whose balance is not
// what its entry moves add up to: moves in minus moves out (intent 0033).
type MoveMismatch struct {
	UserID         string
	Funder         string
	AccountBalance int
	MovesNet       int
}

// FunderSummary is the funder-accounts check of cmd/reconcile, run only while the shadow switch is
// on (intent 0028): with it off the accounts are not kept and would differ by design.
type FunderSummary struct {
	Mismatches []FunderMismatch
	// MoveMismatches: funder accounts that disagree with their entry moves (intent 0033).
	MoveMismatches []MoveMismatch
	// Gaps recorded since the cutoff, logged for the investigation. A short gap needs no check of
	// its own: the shadow can only fall short when its accounts already disagreed with the wallet.
	Gaps []ShadowGap
	// Skipped: the switch was off in the snapshot, so nothing was checked.
	Skipped bool
}

func (s FunderSummary) OK() bool { return len(s.Mismatches) == 0 && len(s.MoveMismatches) == 0 }

// ReconcileFunders compares every user's funder accounts with the wallet and with their entry moves
// in one read-only snapshot, while the shadow switch is on in that same snapshot: read apart, an
// off → clear → on during the run could compare half-rebuilt accounts. Gaps are those recorded at
// or after since.
func ReconcileFunders(ctx context.Context, repo Repo, since time.Time) (FunderSummary, error) {
	var sum FunderSummary
	err := repo.InSnapshot(ctx, func(r Reader) error {
		on, err := r.ShadowOn(ctx)
		if err != nil {
			return err
		}
		if !on {
			sum.Skipped = true
			return nil
		}
		if sum.Mismatches, err = r.FunderMismatches(ctx); err != nil {
			return err
		}
		if sum.MoveMismatches, err = r.MoveMismatches(ctx); err != nil {
			return err
		}
		sum.Gaps, err = r.ShadowGaps(ctx, since)
		return err
	})
	if err != nil {
		return FunderSummary{}, err
	}
	return sum, nil
}

// AccountMismatch is a budget or sponsor account whose slices (Held) differ from the approved issue
// log minus the earn draws (Expected).
type AccountMismatch struct {
	Account  string
	Expected int64
	Held     int64
}

// AccountSummary is the budget and sponsor accounts check of cmd/reconcile (intent 0030). It runs
// whatever the shadow switch says: with it off no earn draws, so the slices must equal the issue log.
type AccountSummary struct {
	Mismatches []AccountMismatch
	// Gaps are earns since the cutoff that their budget could not pay (hard stop in C); logged for
	// Finance, not a mismatch: nothing was drawn for them.
	Gaps []BudgetDraw
}

func (s AccountSummary) OK() bool { return len(s.Mismatches) == 0 }

// ReconcileAccounts compares every budget and sponsor account with the issue log and the draws in
// one read-only snapshot. Gaps are those recorded at or after since.
func ReconcileAccounts(ctx context.Context, repo Repo, since time.Time) (AccountSummary, error) {
	var sum AccountSummary
	err := repo.InSnapshot(ctx, func(r Reader) error {
		var err error
		if sum.Mismatches, err = r.AccountMismatches(ctx); err != nil {
			return err
		}
		sum.Gaps, err = r.BudgetGaps(ctx, since)
		return err
	})
	if err != nil {
		return AccountSummary{}, err
	}
	return sum, nil
}

// EndMismatch is an end account whose slices do not hold its entry moves (in minus out) plus the
// gaps recorded for moves out the slices could not give (intent 0036).
type EndMismatch struct {
	Account  string
	Slices   int64
	MovesNet int64
	Gaps     int64
}

// EndSummary is the end accounts check of cmd/reconcile (intent 0036). It runs whatever the shadow
// switch says: with it off neither the slices nor the moves change.
type EndSummary struct {
	Mismatches []EndMismatch
	// Gaps recorded since the cutoff, logged for Finance: points that finished before the shadow.
	Gaps []EndSliceGap
}

func (s EndSummary) OK() bool { return len(s.Mismatches) == 0 }

// ReconcileEndAccounts compares every end account's slices with its moves and gaps in one
// read-only snapshot. Gaps are those recorded at or after since.
func ReconcileEndAccounts(ctx context.Context, repo Repo, since time.Time) (EndSummary, error) {
	var sum EndSummary
	err := repo.InSnapshot(ctx, func(r Reader) error {
		var err error
		if sum.Mismatches, err = r.EndAccountMismatches(ctx); err != nil {
			return err
		}
		sum.Gaps, err = r.EndSliceGaps(ctx, since)
		return err
	})
	if err != nil {
		return EndSummary{}, err
	}
	return sum, nil
}

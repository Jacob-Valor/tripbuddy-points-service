// Command reconcile compares every wallet with its ledger entries (Spec B.2) and, while the
// funder-accounts shadow switch is on (intent 0028), every user's funder accounts with the wallet
// and with their entry moves (intent 0033); every budget and sponsor account with the approved
// issue log minus the earn draws (intent 0030), and every end account's slices with its entry moves
// plus its gaps (intent 0036), whatever the switch: with it off neither side changes.
// Every vendor payable owed line matches its redeemed voucher and every approved vendor payment
// has its line (intent 0026), whatever the switch.
// Read-only, exits 1 when any disagrees. Runs as the runtime role (DATABASE_URL); no arguments.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	creatorcashpg "github.com/paperplanehq/tripbuddy-points-service/internal/creatorcash/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/payable"
	payablepg "github.com/paperplanehq/tripbuddy-points-service/internal/payable/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/config"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/serve"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	ctx, stop := serve.Context()
	err := run(ctx, log, os.Args[1:])
	stop()
	if err != nil {
		logFailure(log, err)
		os.Exit(1)
	}
}

// playbook is the on-call playbook for exit 1 (Playbooks §4.4, docs/spec-source.md): no alert
// without a playbook (T38).
const playbook = "§4.4 reconcile exit 1"

// logFailure is the line the exit-1 page points at.
func logFailure(log *slog.Logger, err error) {
	log.Error("reconcile failed", slog.Any("error", err), slog.String("playbook", playbook))
}

// errMismatch makes reconcile exit 1 when any wallet disagrees with the ledger.
var errMismatch = errors.New("wallets disagree with the ledger")

// errFunderMismatch makes reconcile exit 1 when funder accounts disagree with the wallet.
var errFunderMismatch = errors.New("funder accounts disagree with the wallet")

// errAccountMismatch makes reconcile exit 1 when a budget or sponsor account disagrees with the
// issue log and the earn draws (intent 0030).
var errAccountMismatch = errors.New("budget and sponsor accounts disagree with the issue log")

// errEndMismatch makes reconcile exit 1 when an end account's slices disagree with its entry moves
// and gaps (intent 0036).
var errEndMismatch = errors.New("end accounts disagree with their moves")

// errVendorMismatch makes reconcile exit 1 when the vendor payable disagrees with the redeemed
// vouchers or the approved payments (intent 0026).
var errVendorMismatch = errors.New("vendor payable disagrees with the redeemed vouchers")

// errUnapprovedCreatorCash makes reconcile exit 1 when a manual creator cash row has no approved,
// two-person creator cash request behind it (intent 0045, v_creator_cash_unapproved).
var errUnapprovedCreatorCash = errors.New("creator cash rows without an approved request")

// gapWindow is how far back shadow gaps are logged: one nightly run's worth.
const gapWindow = 24 * time.Hour

func run(ctx context.Context, log *slog.Logger, args []string) error {
	if len(args) != 0 {
		return errors.New("usage: reconcile (no arguments; DATABASE_URL from the environment)")
	}
	cfg, err := config.LoadReconcile()
	if err != nil {
		return err
	}
	pool, err := pgutil.Open(ctx, cfg.DatabaseURL, pgutil.Reconcile)
	if err != nil {
		return err
	}
	defer pool.Close()
	repo := pgrepo.New(pool)
	// Every check runs even when an earlier one failed, so one run reports all of them; any failure
	// still exits 1. ReconcileFunders reads the shadow switch in its own snapshot.
	return errors.Join(reconcileWallets(ctx, log, repo), reconcileAccounts(ctx, log, repo),
		reconcileEndAccounts(ctx, log, repo), reconcileFunders(ctx, log, repo), reconcileVendors(ctx, log, payablepg.New(pool)),
		reconcileCreatorCash(ctx, log, creatorcashpg.New(pool)))
}

// reconcileVendors: sum of owed lines = sum of redeemed vouchers' shares (less the ones redeemed
// inside payable.PostingWindow, still waiting for cmd/payables), line by line.
func reconcileVendors(ctx context.Context, log *slog.Logger, c payable.Checker) error {
	sum, err := payable.Reconcile(ctx, c, time.Now())
	if err != nil {
		return fmt.Errorf("reconcile vendor payable: %w", err)
	}
	log.Info("reconcile vendor payable", slog.Int64("owed_total_lak", sum.OwedTotal), slog.Int64("redeemed_share_lak", sum.RedeemedShare),
		slog.Int64("unposted_share_lak", sum.UnpostedShare), slog.Int("stale_unposted", sum.StaleUnposted),
		slog.Int("owed_mismatches", sum.OwedMismatches), slog.Int("payment_mismatches", sum.PaymentMismatches),
		slog.Int("negative_vendors", sum.NegativeVendors))
	if !sum.OK() {
		return fmt.Errorf("%w: %d stale unposted vouchers, %d owed lines, %d payments, %d negative vendors", errVendorMismatch,
			sum.StaleUnposted, sum.OwedMismatches, sum.PaymentMismatches, sum.NegativeVendors)
	}
	return nil
}

func reconcileCreatorCash(ctx context.Context, log *slog.Logger, repo *creatorcashpg.Repo) error {
	rows, err := repo.Unapproved(ctx)
	if err != nil {
		return fmt.Errorf("reconcile creator cash: %w", err)
	}
	for _, u := range rows {
		log.Warn("creator cash row without an approved request", slog.Int64("entry_id", u.EntryID), slog.String("user_id", u.UserID),
			slog.String("kind", u.Kind), slog.Int64("amount_lak", u.AmountLAK))
	}
	log.Info("reconcile creator cash", slog.Int("unapproved_rows", len(rows)))
	if len(rows) > 0 {
		return fmt.Errorf("%w: %d rows", errUnapprovedCreatorCash, len(rows))
	}
	return nil
}

func reconcileWallets(ctx context.Context, log *slog.Logger, repo *pgrepo.Repo) error {
	sum, err := ledger.Reconcile(ctx, repo)
	if err != nil {
		return fmt.Errorf("reconcile: %w", err)
	}
	for _, m := range sum.Mismatches {
		log.Warn("wallet mismatch", slog.String("user_id", m.UserID),
			slog.Int("wallet_balance", m.WalletBalance), slog.Int("ledger_balance", m.LedgerBalance),
			slog.Any("wallet_last_activity_at", m.WalletLastActivityAt), slog.Any("ledger_last_activity_at", m.LedgerLastActivityAt))
	}
	log.Info("reconcile", slog.Int("mismatched_wallets", len(sum.Mismatches)),
		slog.Int("balance_mismatches", sum.BalanceMismatches), slog.Int("last_activity_mismatches", sum.ActivityMismatches))
	if !sum.OK() {
		return fmt.Errorf("%w: %d wallets", errMismatch, len(sum.Mismatches))
	}
	return nil
}

func reconcileFunders(ctx context.Context, log *slog.Logger, repo *pgrepo.Repo) error {
	sum, err := ledger.ReconcileFunders(ctx, repo, time.Now().Add(-gapWindow))
	if err != nil {
		return fmt.Errorf("reconcile funder accounts: %w", err)
	}
	if sum.Skipped {
		log.Info("reconcile funder accounts skipped: switch " + ledger.ShadowSwitchKey + " is off")
		return nil
	}
	for _, m := range sum.Mismatches {
		log.Warn("funder accounts mismatch", slog.String("user_id", m.UserID), slog.Int("wallet_balance", m.WalletBalance),
			slog.Int("funder_balance", m.FunderBalance), slog.Int("negative_accounts", m.NegativeAccounts))
	}
	for _, m := range sum.MoveMismatches {
		log.Warn("funder account moves mismatch", slog.String("user_id", m.UserID), slog.String("funder", m.Funder),
			slog.Int("account_balance", m.AccountBalance), slog.Int("moves_net", m.MovesNet))
	}
	for _, g := range sum.Gaps {
		log.Warn("funder shadow gap", slog.Int64("entry_id", g.EntryID), slog.String("user_id", g.UserID),
			slog.String("reason", g.Reason), slog.Int("missing", g.Missing))
	}
	log.Info("reconcile funder accounts", slog.Int("mismatched_users", len(sum.Mismatches)),
		slog.Int("mismatched_move_accounts", len(sum.MoveMismatches)), slog.Int("gaps", len(sum.Gaps)))
	if !sum.OK() {
		return fmt.Errorf("%w: %d users against the wallet, %d accounts against their moves", errFunderMismatch, len(sum.Mismatches), len(sum.MoveMismatches))
	}
	return nil
}

// reconcileAccounts runs whatever the shadow switch says: with it off no earn draws a budget, so
// every account must hold exactly what the approved issue log moved.
func reconcileAccounts(ctx context.Context, log *slog.Logger, repo *pgrepo.Repo) error {
	sum, err := ledger.ReconcileAccounts(ctx, repo, time.Now().Add(-gapWindow))
	if err != nil {
		return fmt.Errorf("reconcile accounts: %w", err)
	}
	for _, m := range sum.Mismatches {
		log.Warn("account mismatch", slog.String("account", m.Account), slog.Int64("expected", m.Expected), slog.Int64("held", m.Held))
	}
	for _, g := range sum.Gaps {
		log.Warn("budget gap", slog.Int64("entry_id", g.EntryID), slog.String("account", g.Account), slog.Int("amount", g.Amount))
	}
	log.Info("reconcile accounts", slog.Int("mismatched_accounts", len(sum.Mismatches)), slog.Int("budget_gaps", len(sum.Gaps)))
	if !sum.OK() {
		return fmt.Errorf("%w: %d accounts", errAccountMismatch, len(sum.Mismatches))
	}
	return nil
}

// reconcileEndAccounts runs whatever the shadow switch says: with it off no move and no end slice
// changes, so the identity still holds.
func reconcileEndAccounts(ctx context.Context, log *slog.Logger, repo *pgrepo.Repo) error {
	sum, err := ledger.ReconcileEndAccounts(ctx, repo, time.Now().Add(-gapWindow))
	if err != nil {
		return fmt.Errorf("reconcile end accounts: %w", err)
	}
	for _, m := range sum.Mismatches {
		log.Warn("end account mismatch", slog.String("account", m.Account), slog.Int64("slices", m.Slices),
			slog.Int64("moves_net", m.MovesNet), slog.Int64("gaps", m.Gaps))
	}
	for _, g := range sum.Gaps {
		log.Warn("end slice gap", slog.Int64("entry_id", g.EntryID), slog.String("account", g.Account), slog.Int("missing", g.Missing))
	}
	log.Info("reconcile end accounts", slog.Int("mismatched_accounts", len(sum.Mismatches)), slog.Int("end_gaps", len(sum.Gaps)))
	if !sum.OK() {
		return fmt.Errorf("%w: %d accounts", errEndMismatch, len(sum.Mismatches))
	}
	return nil
}

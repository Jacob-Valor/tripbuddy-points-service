// Command reconcile compares every wallet with its ledger entries (Spec B.2), read-only, and exits 1
// when any wallet disagrees. Runs as the runtime role (DATABASE_URL); no arguments.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"

	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo"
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
	sum, err := ledger.Reconcile(ctx, pgrepo.New(pool))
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

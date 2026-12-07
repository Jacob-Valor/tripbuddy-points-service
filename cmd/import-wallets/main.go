// Command import-wallets carries the old backend wallets into the ledger (Spec B.0, intent 0025)
// from a CSV exported on a backend read replica (ops/wallet-migration.md); this service never
// connects to the backend database. Dry run by default; -apply writes one transaction per user and
// then checks every user from the database. Exit 1 on a refused file, any mismatch or a failed
// check. Runs as the runtime role (DATABASE_URL).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/config"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/serve"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	ctx, stop := serve.Context()
	err := run(ctx, log, os.Args[1:], os.Stdin, time.Now)
	stop()
	if err != nil {
		log.Error("import-wallets failed", slog.Any("error", err))
		os.Exit(1)
	}
}

var (
	errUsage    = errors.New("usage: import-wallets -file <export.csv | -> [-apply] (DATABASE_URL from the environment)")
	errMismatch = errors.New("migration checks failed (Spec B.0 step 4)")
)

func run(ctx context.Context, log *slog.Logger, args []string, stdin io.Reader, now func() time.Time) error {
	fs := flag.NewFlagSet("import-wallets", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	file := fs.String("file", "", "the export (user_id,old_balance,creator_points,creator_lak); - reads stdin")
	apply := fs.Bool("apply", false, "write the migration; without it nothing is written")
	if err := fs.Parse(args); err != nil || *file == "" || fs.NArg() != 0 {
		return errUsage
	}
	cfg, err := config.LoadImportWallets()
	if err != nil {
		return err
	}
	ms, err := readFile(*file, stdin)
	if err != nil {
		return err
	}
	totals, err := ledger.SumMigrations(ms)
	if err != nil {
		return err
	}
	logTotals(log, totals)

	pool, err := pgutil.Open(ctx, cfg.DatabaseURL, pgutil.ImportWallets)
	if err != nil {
		return err
	}
	defer pool.Close()
	mig := ledger.NewMigrator(pgrepo.New(pool), now)
	before, err := check(ctx, log, mig, ms, "before writing")
	if err != nil {
		return err
	}
	if !*apply {
		log.Info("dry run: nothing written; run again with -apply to write", slog.Int("to_migrate", len(before.Pending)))
		return nil
	}
	applied, skipped := 0, 0
	for _, m := range before.Pending {
		ok, err := mig.Apply(ctx, m)
		if err != nil {
			log.Info("import stopped", slog.Int("applied", applied), slog.Int("already_migrated", skipped))
			return fmt.Errorf("user %s (%d of %d): %w", m.UserID, applied+skipped+1, len(before.Pending), err)
		}
		if ok {
			applied++
		} else {
			skipped++
		}
	}
	log.Info("import written", slog.Int("applied", applied), slog.Int("already_migrated", skipped))
	after, err := check(ctx, log, mig, ms, "after writing")
	if err != nil {
		return err
	}
	if len(after.Pending) > 0 {
		return fmt.Errorf("%w: %d users still not migrated", errMismatch, len(after.Pending))
	}
	return nil
}

func readFile(name string, stdin io.Reader) ([]ledger.WalletMigration, error) {
	if name == "-" {
		return ledger.ParseOldWallets(stdin)
	}
	f, err := os.Open(name) //nolint:gosec // G304: the operator names the export file; it is only read
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return ledger.ParseOldWallets(f)
}

// check logs one line per failing user (internal user id and the check, as cmd/reconcile does) and
// a count line; any failure is errMismatch, so nothing more is written.
func check(ctx context.Context, log *slog.Logger, mig *ledger.Migrator, ms []ledger.WalletMigration, when string) (ledger.MigrationCheck, error) {
	c, err := mig.Check(ctx, ms)
	if err != nil {
		return c, fmt.Errorf("check %s: %w", when, err)
	}
	for _, f := range c.Failures {
		log.Warn("migration check failed", slog.String("when", when), slog.String("user_id", f.UserID), slog.String("problem", f.Problem))
	}
	log.Info("migration check", slog.String("when", when), slog.Int("users", len(ms)), slog.Int("migrated", c.Done),
		slog.Int("to_migrate", len(c.Pending)), slog.Int("failed", len(c.Failures)))
	if !c.OK() {
		return c, fmt.Errorf("%w %s: %d users", errMismatch, when, len(c.Failures))
	}
	return c, nil
}

// logTotals is the summary for ops and finance (ops/wallet-migration.md "What finance gets").
func logTotals(log *slog.Logger, t ledger.MigrationTotals) {
	log.Info("file totals",
		slog.Int("users", t.Users),
		slog.Int64("old_points", t.OldPoints),
		slog.Int64("new_points", t.NewPoints),
		slog.Int64("creator_points", t.CreatorPoints),
		slog.Int64("creator_lak", t.CreatorLAK),
		slog.Int64("creator_lak_carried", t.CreatorLAKCarried),
		slog.Int("shortfall_users", t.ShortfallUsers),
		slog.Int64("shortfall_old_points", t.Shortfall),
		slog.Int("no_creator_row_users", t.NoCreatorRowUsers),
		slog.Int64("creator_lak_not_carried", t.CreatorLAKNotCarried),
		slog.Int("lak_difference_users", t.LAKDifferenceUsers),
		slog.Int64("lak_difference", t.LAKDifference))
}

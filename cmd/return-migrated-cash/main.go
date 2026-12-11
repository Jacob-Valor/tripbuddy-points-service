// Command return-migrated-cash gives the migrated creator cash of the old wallet migration back as
// Buddy Points to users who were not payout-ready before CREATOR_LAUNCH_DAY + 6 months (intent
// 0046), one transaction per user. Dry run unless RETURN_APPLY=true; an applied run is refused
// before the deadline + 7 days. Every run checks the records afterwards and exits 1 on a
// difference. Runs as the runtime role (DATABASE_URL); no arguments; one-off, run by hand
// (ops/migrated-cash.md).
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/creator"
	creatorpg "github.com/paperplanehq/tripbuddy-points-service/internal/creator/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/config"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/serve"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	ctx, stop := serve.Context()
	err := run(ctx, log, os.Args[1:], time.Now)
	stop()
	if err != nil {
		log.Error("return-migrated-cash failed", slog.Any("error", err))
		os.Exit(1)
	}
}

func run(ctx context.Context, log *slog.Logger, args []string, now func() time.Time) error {
	if len(args) != 0 {
		return errors.New("usage: return-migrated-cash (no arguments; DATABASE_URL, CREATOR_LAUNCH_DAY, RETURN_APPLY from the environment)")
	}
	cfg, err := config.LoadReturnMigratedCash()
	if err != nil {
		return err
	}
	pool, err := pgutil.Open(ctx, cfg.DatabaseURL, pgutil.ReturnMigratedCash)
	if err != nil {
		return err
	}
	defer pool.Close()
	repo := pgrepo.New(pool).WithCreatorLock(func(t pgx.Tx) ledger.CreatorLock { return creatorpg.WithTx(t) })
	r, err := ledger.NewReturner(repo, now).Run(ctx, ledger.ReturnOptions{
		LaunchDay: cfg.LaunchDay, Deadline: creator.Deadline(cfg.LaunchDay, earn.Lao), Apply: cfg.Apply,
	})
	line := "due"
	if cfg.Apply {
		line = "returned"
	}
	for _, c := range r.Due {
		log.Info(line, slog.String("user_id", c.UserID), slog.Int64("migration_lak", c.MigrationLAK),
			slog.Int64("balance_lak", c.BalanceLAK), slog.Int64("returned_lak", c.ReturnedLAK), slog.Int64("points", c.Points))
	}
	for _, m := range r.Mismatches {
		log.Warn("return check failed", slog.String("user_id", m.UserID), slog.String("problem", m.Problem))
	}
	lak, points, rounding := r.Totals()
	attrs := []any{
		slog.Bool("apply", cfg.Apply),
		slog.String("launch_day", cfg.LaunchDay.Format(time.DateOnly)),
		slog.Time("deadline", r.Deadline.UTC()),
		slog.Time("apply_from", r.ApplyFrom.UTC()),
		slog.Int("users", len(r.Due)),
		slog.Int64("returned_lak", lak),
		slog.Int64("points", points),
		slog.Int64("rounding_lak", rounding),
		slog.Int("mismatches", len(r.Mismatches)),
	}
	for _, reason := range ledger.ReturnSkips {
		attrs = append(attrs, slog.Int("skipped_"+reason, r.Skipped[reason]))
	}
	log.Info("migrated cash return", attrs...)
	if err != nil {
		return fmt.Errorf("return: %w", err)
	}
	if !cfg.Apply {
		log.Info("dry run: nothing written; set RETURN_APPLY=true to write after finance signs off")
	}
	return nil
}

// Command deletion writes one entry removing the whole balance of each user whose account deletion
// is still pending DELETION_GRACE_DAYS (default 30) days after it was requested (Spec §3.2, intent
// 0053), one transaction per user, at most DELETION_MAX_USERS users per run. Dry run unless
// DELETION_APPLY=true. Refuses to run while any wallet disagrees with the ledger. Runs as the
// runtime role (DATABASE_URL); no arguments.
package main

import (
	"context"
	"errors"
	"fmt"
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
	err := run(ctx, log, os.Args[1:], time.Now)
	stop()
	if err != nil {
		log.Error("deletion failed", slog.Any("error", err))
		os.Exit(1)
	}
}

func run(ctx context.Context, log *slog.Logger, args []string, now func() time.Time) error {
	if len(args) != 0 {
		return errors.New("usage: deletion (no arguments; DATABASE_URL, DELETION_APPLY, DELETION_GRACE_DAYS, DELETION_MAX_USERS from the environment)")
	}
	cfg, err := config.LoadDeletion()
	if err != nil {
		return err
	}
	pool, err := pgutil.Open(ctx, cfg.DatabaseURL, pgutil.Deletion)
	if err != nil {
		return err
	}
	defer pool.Close()
	grace := time.Duration(cfg.GraceDays) * 24 * time.Hour
	r, err := ledger.NewDeleter(pgrepo.New(pool), now).Run(ctx, ledger.DeletionOptions{Grace: grace, MaxUsers: cfg.MaxUsers, Apply: cfg.Apply})
	log.Info("deletion",
		slog.Bool("apply", cfg.Apply),
		slog.Time("cutoff", r.Cutoff),
		slog.Int("due_users", r.Due),
		slog.Int64("due_points", r.DuePoints),
		slog.Int("forfeited_users", r.Forfeited),
		slog.Int64("forfeited_points", r.ForfeitedPoints),
		slog.Int("skipped_changed", r.SkippedChanged),
		slog.Int("skipped_empty", r.SkippedEmpty),
		slog.Int("vouchers_cancelled", r.VouchersCancelled),
		slog.Bool("capped", r.Capped))
	if err != nil {
		return fmt.Errorf("deletion: %w", err)
	}
	if !cfg.Apply {
		log.Info("dry run: nothing written; set DELETION_APPLY=true to write")
	}
	if r.Capped {
		log.Warn("DELETION_MAX_USERS reached: more users are due; the next run continues")
	}
	return nil
}

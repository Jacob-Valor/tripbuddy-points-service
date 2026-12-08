// Command expire writes one expiry entry for the whole balance of each user with no activity for
// EXPIRY_INACTIVE_MONTHS (default 12) Lao months (Spec B.2, intent 0035), one transaction per user,
// at most EXPIRY_MAX_USERS users per run. Dry run unless EXPIRY_APPLY=true. Refuses to run while
// any wallet disagrees with the ledger. Runs as the runtime role (DATABASE_URL); no arguments.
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
		log.Error("expire failed", slog.Any("error", err))
		os.Exit(1)
	}
}

func run(ctx context.Context, log *slog.Logger, args []string, now func() time.Time) error {
	if len(args) != 0 {
		return errors.New("usage: expire (no arguments; DATABASE_URL, EXPIRY_APPLY, EXPIRY_INACTIVE_MONTHS, EXPIRY_MAX_USERS from the environment)")
	}
	cfg, err := config.LoadExpiry()
	if err != nil {
		return err
	}
	pool, err := pgutil.Open(ctx, cfg.DatabaseURL, pgutil.Expire)
	if err != nil {
		return err
	}
	defer pool.Close()
	r, err := ledger.NewExpirer(pgrepo.New(pool), now).Run(ctx, ledger.ExpiryOptions{Months: cfg.Months, MaxUsers: cfg.MaxUsers, Apply: cfg.Apply})
	log.Info("expiry",
		slog.Bool("apply", cfg.Apply),
		slog.Time("cutoff", r.Cutoff),
		slog.String("window_end_lao", r.WindowEnd.Format(time.DateOnly)),
		slog.Int("due_users", r.Due),
		slog.Int64("due_points", r.DuePoints),
		slog.Int("expired_users", r.Expired),
		slog.Int64("expired_points", r.ExpiredPoints),
		slog.Int("skipped_active", r.SkippedActive),
		slog.Int("skipped_locked", r.SkippedLocked),
		slog.Int("skipped_empty", r.SkippedEmpty),
		slog.Bool("capped", r.Capped))
	if err != nil {
		return fmt.Errorf("expiry: %w", err)
	}
	if !cfg.Apply {
		log.Info("dry run: nothing written; set EXPIRY_APPLY=true to write")
	}
	if r.Capped {
		log.Warn("EXPIRY_MAX_USERS reached: more users are due; the next run continues")
	}
	return nil
}

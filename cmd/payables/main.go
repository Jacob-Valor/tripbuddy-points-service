// Command payables posts the vendor payable's owed lines (intent 0026): one line per redeemed
// voucher not yet posted, its copied tripbuddy_share_lak, owed to its vendor. A catch-up: safe to
// run any time, twice or concurrently (a line is keyed by its voucher), so the hourly CronJob keeps
// the statements whole until the voucher redeem posts the line in its own transaction
// (payable/pgrepo.PostOwedForVoucher). Runs as the runtime role (DATABASE_URL); no arguments.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"

	killswitchpg "github.com/paperplanehq/tripbuddy-points-service/internal/killswitch/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/payable"
	"github.com/paperplanehq/tripbuddy-points-service/internal/payable/pgrepo"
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
		log.Error("payables failed", slog.Any("error", err))
		os.Exit(1)
	}
}

func run(ctx context.Context, log *slog.Logger, args []string) error {
	if len(args) != 0 {
		return errors.New("usage: payables (no arguments; DATABASE_URL, PAYABLES_BATCH from the environment)")
	}
	cfg, err := config.LoadPayables()
	if err != nil {
		return err
	}
	pool, err := pgutil.Open(ctx, cfg.DatabaseURL, pgutil.Payables)
	if err != nil {
		return err
	}
	defer pool.Close()
	n, err := payable.NewService(pgrepo.New(pool), killswitchpg.New(pool), nil).PostOwed(ctx, cfg.Batch)
	log.Info("payables", slog.Int("owed_lines_posted", n))
	if err != nil {
		return fmt.Errorf("payables: %w", err)
	}
	return nil
}

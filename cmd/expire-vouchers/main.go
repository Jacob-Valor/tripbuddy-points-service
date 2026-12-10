// Command expire-vouchers closes every issued voucher past its validity and gives its points back,
// locked for 24 h (Spec §2.2, intent 0034), one transaction per voucher, at most VOUCHER_EXPIRY_MAX
// vouchers per run. Unlike cmd/expire it has no dry run: it returns points, it never takes them.
// Runs as the runtime role (DATABASE_URL); no arguments.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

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
		log.Error("expire-vouchers failed", slog.Any("error", err))
		os.Exit(1)
	}
}

func run(ctx context.Context, log *slog.Logger, args []string, now func() time.Time) error {
	if len(args) != 0 {
		return errors.New("usage: expire-vouchers (no arguments; DATABASE_URL, VOUCHER_EXPIRY_MAX from the environment)")
	}
	cfg, err := config.LoadVoucherExpiry()
	if err != nil {
		return err
	}
	pool, err := pgutil.Open(ctx, cfg.DatabaseURL, pgutil.ExpireVouchers)
	if err != nil {
		return err
	}
	defer pool.Close()
	repo := pgrepo.New(pool)
	// No switches: expiry is not a redeem, and a refund must not wait on a kill switch.
	svc := ledger.NewService(repo, nil, earn.Default, now)
	r, err := ledger.NewVouchers(svc, repo, nil, ledger.DefaultVoucherSettings, nil, now).ExpireVouchers(ctx, cfg.MaxVouchers)
	// A failed voucher rolled back and stays open; the run went on with the rest (ops/voucher-expiry.md).
	for _, f := range r.Failed {
		log.Error("voucher expiry failed", slog.Int64("voucher_id", f.VoucherID), slog.Any("error", f.Err))
	}
	log.Info("voucher expiry", slog.Int("expired", r.Expired), slog.Int64("voucher_points", r.VoucherPoints),
		slog.Int("skipped", r.Skipped), slog.Int("failed", len(r.Failed)))
	if err != nil {
		return fmt.Errorf("voucher expiry: %w", err)
	}
	if r.Expired+r.Skipped+len(r.Failed) >= cfg.MaxVouchers {
		log.Warn("VOUCHER_EXPIRY_MAX reached: more vouchers may be due; the next run continues")
	}
	if len(r.Failed) > 0 {
		return fmt.Errorf("voucher expiry: %d voucher(s) failed, first %d: %w", len(r.Failed), r.Failed[0].VoucherID, r.Failed[0].Err)
	}
	return nil
}

// Command close closes the previous finished Lao month (intent 0031, runbook ops/close.md): the
// closing balance of every account goes to period_closes once, each row hashed into a chain. A month
// already closed is verified, never rewritten. CLOSE_MONTH=YYYY-MM picks another month and
// CLOSE_VERIFY=true only verifies. Runs as points_report (REPORT_DATABASE_URL). Exit 1 on any
// mismatch or refusal: a P1 (ops/close.md).
package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/config"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
)

func main() {
	cfg, err := config.LoadClose()
	if err != nil {
		slog.Error("close did not start", slog.Any("error", err))
		os.Exit(1)
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	err = run(ctx, cfg, log, time.Now())
	cancel()
	if err != nil {
		log.Error("close failed", slog.Any("error", err), slog.String("runbook", "ops/close.md"))
		os.Exit(1)
	}
}

func run(ctx context.Context, cfg config.Close, log *slog.Logger, now time.Time) error {
	pool, err := pgutil.Open(ctx, cfg.DatabaseURL, pgutil.Report)
	if err != nil {
		return err
	}
	defer pool.Close()

	month := cfg.Month
	if month.IsZero() {
		month = earn.PreviousLaoMonth(now)
	}
	c := ledger.NewCloser(pgrepo.New(pool), func() time.Time { return now })
	var res ledger.CloseResult
	if cfg.Verify {
		res, err = c.Verify(ctx, month)
	} else {
		res, err = c.Close(ctx, month)
	}
	if err != nil {
		return err
	}
	last := res.Rows[len(res.Rows)-1]
	log.Info("period close", slog.String("month", month.Format("2006-01")), slog.Bool("already_closed", res.AlreadyClosed),
		slog.Int("rows", len(res.Rows)), slog.String("sha256", last.SHA256))
	return nil
}

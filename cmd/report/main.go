// Command report builds and stores the monthly points-outstanding report (Spec D.9) as
// points_report. Run on the 1st as a CronJob; REPORT_MONTH=YYYY-MM re-runs a month (a stored month
// is returned unchanged). Exit 1 when the movement does not add up: finance must not sign it off.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paperplanehq/tripbuddy-points-service/internal/config"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
	"github.com/paperplanehq/tripbuddy-points-service/internal/report"
	"github.com/paperplanehq/tripbuddy-points-service/internal/report/pgstore"
)

// createdBy marks runs made by the job (staff downloads never create runs).
const createdBy = "report-job"

func main() {
	cfg, err := config.LoadReport()
	if err != nil {
		slog.Error("report did not start", slog.Any("error", err))
		os.Exit(1)
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	err = run(ctx, cfg, log, time.Now())
	cancel()
	if err != nil {
		log.Error("report failed", slog.Any("error", err))
		os.Exit(1)
	}
}

func run(ctx context.Context, cfg config.Report, log *slog.Logger, now time.Time) error {
	poolCfg, err := pgutil.PoolConfig(cfg.DatabaseURL, 2)
	if err != nil {
		return fmt.Errorf("database url: %w", err)
	}
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	defer pool.Close()

	month := cfg.Month
	if month.IsZero() {
		month = report.PreviousMonth(now)
	}
	r, err := report.NewService(pgstore.New(pool), report.Default, func() time.Time { return now }).Monthly(ctx, month, createdBy)
	if err != nil {
		return err
	}
	log.Info("report", slog.String("month", r.Month.Format("2006-01")), slog.Int64("closing", r.Closing),
		slog.Int64("difference", r.Difference), slog.Bool("growth_alert", r.Alert), slog.String("sha256", fmt.Sprintf("%x", r.SHA256)))
	if r.Difference != 0 {
		return errors.New("movement does not add up to the closing balance: investigate before sign-off (ops/report.md)")
	}
	return nil
}

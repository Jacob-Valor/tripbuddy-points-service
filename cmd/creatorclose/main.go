// Command creatorclose closes one Lao month of creator cash (intent 0042 req. 13-18, runbook
// ops/creator-close.md): from the counted days it writes each creator's line, month_close row and
// hold, then the run row, in one transaction. CREATOR_CLOSE_MONTH=YYYY-MM picks the month (default:
// the previous Lao month); CREATOR_MONTHLY_BUDGET_LAK is required. Runs as points_app
// (DATABASE_URL). Refused before 02:00 Lao time on the 15th of the next month; a month already
// closed writes nothing and exits 0. Exit 1 on any refusal or failure.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/creatorcash"
	"github.com/paperplanehq/tripbuddy-points-service/internal/creatorcash/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/config"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
)

func main() {
	cfg, err := config.LoadCreatorClose()
	if err != nil {
		slog.Error("creatorclose did not start", slog.Any("error", err))
		os.Exit(1)
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	err = run(ctx, cfg, log, time.Now())
	cancel()
	if err != nil {
		log.Error("creatorclose failed", slog.Any("error", err), slog.String("runbook", "ops/creator-close.md"))
		os.Exit(1)
	}
}

func run(ctx context.Context, cfg config.CreatorClose, log *slog.Logger, now time.Time) error {
	rates, err := creatorcash.NewRates(creatorcash.RateSettings(cfg.CreatorRates))
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	month := cfg.Month
	if month.IsZero() {
		month = earn.PreviousLaoMonth(now)
	}
	if at := creatorcash.CloseAt(month); now.Before(at) {
		return fmt.Errorf("%w: %s closes from %s (02:00 Lao time on the 15th)", creatorcash.ErrTooEarly, month.Format("2006-01"), at.Format(time.RFC3339))
	}
	pool, err := pgutil.Open(ctx, cfg.DatabaseURL, pgutil.CreatorClose)
	if err != nil {
		return err
	}
	defer pool.Close()

	res, err := creatorcash.NewCloser(pgrepo.NewStore(pool), rates, cfg.BudgetLAK, func() time.Time { return now }).Close(ctx, month)
	if err != nil {
		return err
	}
	if res.AlreadyClosed {
		log.Info("creator cash month already closed", slog.String("month", month.Format("2006-01")))
		return nil
	}
	r := res.Run
	log.Info("creator cash close", slog.String("month", month.Format("2006-01")), slog.Int("creators", len(res.Lines)),
		slog.Int64("budget_lak", r.Budget), slog.Int64("full_lak", r.Full), slog.Int64("capped_lak", r.Capped),
		slog.Int64("cut_lak", r.Cut), slog.Int64("held_lak", r.Held), slog.Int64("final_lak", r.Final),
		slog.String("factor", fmt.Sprintf("%d/%d", r.FactorNum, r.FactorDen)))
	return nil
}

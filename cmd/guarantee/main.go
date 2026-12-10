// Command guarantee writes one Lao month's Founding Creator guarantee lines (intent 0044 Part 2,
// runbook ops/guarantee.md): one line per creator for whom the month is a guarantee month, each in
// its own transaction under the creator's creators lock. GUARANTEE_MONTH=YYYY-MM picks the month
// (default: the previous Lao month); CREATOR_LAUNCH_DAY is required. Runs as points_app
// (DATABASE_URL). Refused while cmd/creatorclose has not closed the month, and for a month that ends
// before the launch day; a re-run writes only the missing lines and exits 0. Exit 1 on any refusal
// or failure.
package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/creatorcash"
	"github.com/paperplanehq/tripbuddy-points-service/internal/creatorcash/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	killswitchpg "github.com/paperplanehq/tripbuddy-points-service/internal/killswitch/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/config"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
)

func main() {
	cfg, err := config.LoadGuarantee()
	if err != nil {
		slog.Error("guarantee did not start", slog.Any("error", err))
		os.Exit(1)
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	err = run(ctx, cfg, log, time.Now())
	cancel()
	if err != nil {
		log.Error("guarantee failed", slog.Any("error", err), slog.String("runbook", "ops/guarantee.md"))
		os.Exit(1)
	}
}

func run(ctx context.Context, cfg config.Guarantee, log *slog.Logger, now time.Time) error {
	month := cfg.Month
	if month.IsZero() {
		month = earn.PreviousLaoMonth(now)
	}
	pool, err := pgutil.Open(ctx, cfg.DatabaseURL, pgutil.Guarantee)
	if err != nil {
		return err
	}
	defer pool.Close()

	res, err := creatorcash.ComputeGuarantee(ctx, pgrepo.NewStore(pool), killswitchpg.New(pool), month, cfg.LaunchDay, now.UTC())
	if err != nil {
		return err
	}
	attrs := []any{slog.String("month", month.Format("2006-01")), slog.Bool("switch_on", res.SwitchOn), slog.Int("existing", res.Existing)}
	for _, o := range creatorcash.GuaranteeOutcomes {
		if n := res.Written[o]; n > 0 {
			attrs = append(attrs, slog.Int(o, n))
		}
	}
	log.Info("guarantee lines", attrs...)
	return nil
}

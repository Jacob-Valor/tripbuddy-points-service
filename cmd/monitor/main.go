// Command monitor checks the ledger every MONITOR_INTERVAL and raises alerts (spec 0002 §5–10):
// P1 to the Telegram on-call chat with an Acknowledge button and SMS escalation, P2 to the P2 chat
// in working hours, or everything to the log with MONITOR_SINK=log. One instance runs at a time
// (Postgres advisory lock); a second one waits.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/clients/github"
	"github.com/paperplanehq/tripbuddy-points-service/internal/clients/telbiz"
	"github.com/paperplanehq/tripbuddy-points-service/internal/clients/telegram"
	"github.com/paperplanehq/tripbuddy-points-service/internal/monitor"
	"github.com/paperplanehq/tripbuddy-points-service/internal/monitor/notify"
	"github.com/paperplanehq/tripbuddy-points-service/internal/monitor/pgstore"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/config"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/serve"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg, err := config.LoadMonitor()
	if err != nil {
		log.Error("monitor did not start", slog.Any("error", err))
		os.Exit(1)
	}
	log = slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	ctx, stop := serve.Context()
	err = run(ctx, cfg, log, deps{now: time.Now})
	stop()
	if err != nil {
		log.Error("monitor stopped", slog.Any("error", err))
		os.Exit(1)
	}
}

// deps are the test seams: the clock and how often a waiting instance retries the lock.
type deps struct {
	now       func() time.Time
	lockRetry time.Duration
	pollRetry time.Duration
}

// run waits for the single-instance lock, then runs the rules (and, with the Telegram sink, the
// Acknowledge long poll) until ctx ends.
func run(ctx context.Context, cfg config.Monitor, log *slog.Logger, d deps) error {
	if d.lockRetry == 0 {
		d.lockRetry = 15 * time.Second
	}
	if d.pollRetry == 0 {
		d.pollRetry = 5 * time.Second
	}
	pool, err := pgutil.Open(ctx, cfg.DatabaseURL, pgutil.Monitor)
	if err != nil {
		return err
	}
	defer pool.Close()

	st := pgstore.New(pool)
	settings := cfg.Settings()
	m := &monitor.Monitor{Settings: settings, Store: st, Sink: monitor.LogSink{Log: log}, Now: d.now, Log: log}
	if cfg.Dispatches() {
		m.Dispatch = notify.Dispatcher{Client: github.New(cfg.GitHubAPIURL, cfg.GitHubDispatchToken, nil), Repo: cfg.GitHubRepository}
	}
	var tg *notify.Telegram
	if cfg.Sink == config.SinkTelegram {
		tg = &notify.Telegram{
			Bot:          telegram.New(cfg.TelegramAPIURL, cfg.BotToken, nil),
			SMS:          telbiz.New(cfg.TelbizAPIURL, cfg.TelbizClientID, cfg.TelbizSecret, nil),
			OncallChatID: cfg.OncallChatID,
			P2ChatID:     cfg.P2ChatID,
			Phones:       cfg.OncallPhones,
			RunbookURL:   cfg.RunbookURL,
			AckTimeout:   settings.AckTimeout,
			Store:        st,
			Now:          d.now,
			Log:          log,
		}
		m.Sink = tg
	}

	lock, err := pgstore.WaitLock(ctx, pool, d.lockRetry, func() {
		log.Info("another monitor holds the lock; waiting")
	})
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return fmt.Errorf("monitor lock: %w", err)
	}
	defer lock.Release(context.WithoutCancel(ctx))
	log.Info("monitor lock acquired", slog.String("sink", cfg.Sink), slog.Duration("interval", cfg.Interval),
		slog.Bool("breach_dispatch", cfg.Dispatches()))

	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	if tg != nil {
		wg.Go(func() { tg.Poll(ctx, d.pollRetry) })
	}
	err = m.Run(ctx, lock.Check)
	cancel()
	wg.Wait()
	log.Info("monitor stopped")
	return err
}

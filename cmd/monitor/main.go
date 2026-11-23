// Command monitor checks the ledger every MONITOR_INTERVAL and raises alerts (spec 0002 §5–10):
// P1 to the Telegram on-call chat with an Acknowledge button and SMS escalation, P2 to the P2 chat
// in working hours, or everything to the log with MONITOR_SINK=log. One instance runs at a time
// (Postgres advisory lock); a second one waits.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paperplanehq/tripbuddy-points-service/internal/config"
	"github.com/paperplanehq/tripbuddy-points-service/internal/monitor"
	"github.com/paperplanehq/tripbuddy-points-service/internal/monitor/pgstore"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/github"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/telbiz"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/telegram"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg, err := config.LoadMonitor()
	if err != nil {
		log.Error("monitor did not start", slog.Any("error", err))
		os.Exit(1)
	}
	log = slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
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
	poolCfg, err := pgstore.PoolConfig(cfg.DatabaseURL)
	if err != nil {
		return errors.New("DATABASE_URL is not a valid Postgres URL")
	}
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	defer pool.Close()

	st := pgstore.New(pool)
	settings := monitor.Default
	settings.Interval, settings.AckTimeout = cfg.Interval, cfg.AckTimeout
	m := &monitor.Monitor{Settings: settings, Store: st, Sink: monitor.LogSink{Log: log}, Now: d.now, Log: log}
	if cfg.Dispatches() {
		m.Dispatch = dispatcher{c: github.New(cfg.GitHubAPIURL, cfg.GitHubDispatchToken, nil), repo: cfg.GitHubRepository}
	}
	var tg *monitor.Telegram
	if cfg.Sink == config.SinkTelegram {
		tg = &monitor.Telegram{
			Bot:          bot{telegram.New(cfg.TelegramAPIURL, cfg.BotToken, nil)},
			SMS:          telbiz.New(cfg.TelbizAPIURL, cfg.TelbizClientID, cfg.TelbizSecret, nil),
			OncallChatID: cfg.OncallChatID,
			P2ChatID:     cfg.P2ChatID,
			Phones:       cfg.OncallPhones,
			RunbookURL:   cfg.RunbookURL,
			AckTimeout:   cfg.AckTimeout,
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

// breachEventType is the repository_dispatch type band-breach.yml listens for.
const breachEventType = "band-breach"

// dispatcher sends newly opened alerts to GitHub (band-breach.yml).
type dispatcher struct {
	c    *github.Client
	repo string
}

func (d dispatcher) Dispatch(ctx context.Context, e monitor.BreachEvent) error {
	return d.c.Dispatch(ctx, d.repo, breachEventType, e)
}

// bot adapts the Telegram client to monitor.Bot.
type bot struct{ c *telegram.Client }

// longPoll is how long one getUpdates call waits for a button press.
const longPoll = 30 * time.Second

func (b bot) Send(ctx context.Context, chatID int64, text string, replyTo int64, ackData string) (int64, error) {
	req := telegram.SendMessage{ChatID: chatID, Text: text}
	if replyTo != 0 {
		req.ReplyParameters = &telegram.ReplyParameters{MessageID: replyTo, AllowSendingWithoutReply: true}
	}
	if ackData != "" {
		req.ReplyMarkup = &telegram.InlineKeyboard{InlineKeyboard: [][]telegram.InlineButton{{{Text: "Acknowledge", CallbackData: ackData}}}}
	}
	msg, err := b.c.SendMessage(ctx, req)
	return msg.MessageID, err
}

func (b bot) Edit(ctx context.Context, chatID, messageID int64, text string) error {
	return b.c.EditMessageText(ctx, chatID, messageID, text)
}

func (b bot) Answer(ctx context.Context, callbackID, text string) error {
	return b.c.AnswerCallbackQuery(ctx, callbackID, text)
}

func (b bot) Updates(ctx context.Context, offset int64) ([]monitor.Update, error) {
	ups, err := b.c.GetUpdates(ctx, offset, longPoll)
	if err != nil {
		return nil, err
	}
	out := make([]monitor.Update, len(ups))
	for i, u := range ups {
		out[i].ID = u.UpdateID
		q := u.CallbackQuery
		if q == nil || q.Message == nil {
			continue
		}
		out[i].Callback = &monitor.Callback{ID: q.ID, Data: q.Data, ChatID: q.Message.Chat.ID, MessageID: q.Message.MessageID, From: who(q.From)}
	}
	return out, nil
}

// who names the Telegram user for acked_by: @username, else the first name, else the user id.
func who(u telegram.User) string {
	switch {
	case u.Username != "":
		return "@" + u.Username
	case strings.TrimSpace(u.FirstName) != "":
		return strings.TrimSpace(u.FirstName)
	}
	return "user " + strconv.FormatInt(u.ID, 10)
}

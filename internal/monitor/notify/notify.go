// Package notify delivers monitor alerts: Telegram messages with an Acknowledge button, Telbiz SMS
// escalation and the long poll that handles the button presses, and the GitHub dispatch that starts
// the band-breach workflow. It is the adapter side of internal/monitor (rules, lifecycle and the
// message texts stay there) and consumes the platform clients' types directly.
package notify

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/monitor"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/github"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/telegram"
)

// Bot is the slice of platform/telegram.Client the monitor uses.
type Bot interface {
	SendMessage(ctx context.Context, m telegram.SendMessage) (telegram.Message, error)
	EditMessageText(ctx context.Context, chatID, messageID int64, text string) error
	AnswerCallbackQuery(ctx context.Context, callbackID, text string) error
	GetUpdates(ctx context.Context, offset int64, wait time.Duration) ([]telegram.Update, error)
}

// SMS is the slice of platform/telbiz.Client the monitor uses.
type SMS interface {
	SendSMS(ctx context.Context, phone, message string) error
}

// OffsetKey is the monitor_state key of the next Telegram update id.
const OffsetKey = "telegram.update_offset"

const (
	ackPrefix = "ack:"
	// longPoll is how long one getUpdates call waits for a button press.
	longPoll = 30 * time.Second
)

// Store is the Telegram side of the monitor database (internal/monitor/pgstore).
type Store interface {
	// AckAlert sets acked_at/acked_by unless already set. It returns the alert as stored and
	// whether this call acknowledged it; monitor.ErrNotFound for an unknown id.
	AckAlert(ctx context.Context, id int64, by string, now time.Time) (monitor.Alert, bool, error)
	State(ctx context.Context, key string) (value string, ok bool, err error)
	SetState(ctx context.Context, key, value string) error
}

// Telegram is the production monitor.Sink: P1 to the on-call chat with an Acknowledge button, P2 to
// the P2 chat, escalation by SMS. Poll handles the button presses.
type Telegram struct {
	Bot          Bot
	SMS          SMS
	OncallChatID int64
	P2ChatID     int64
	Phones       []string
	RunbookURL   string
	AckTimeout   time.Duration
	Store        Store
	Now          func() time.Time
	Log          *slog.Logger
}

var _ monitor.Sink = (*Telegram)(nil)

func (t *Telegram) chat(s monitor.Severity) int64 {
	if s == monitor.P1 {
		return t.OncallChatID
	}
	return t.P2ChatID
}

func (t *Telegram) Opened(ctx context.Context, a monitor.Alert) (monitor.MessageRef, error) {
	chat := t.chat(a.Severity)
	req := telegram.SendMessage{ChatID: chat, Text: monitor.OpenedText(a, t.RunbookURL)}
	if a.Severity == monitor.P1 {
		req.ReplyMarkup = &telegram.InlineKeyboard{InlineKeyboard: [][]telegram.InlineButton{{{
			Text: "Acknowledge", CallbackData: ackPrefix + strconv.FormatInt(a.ID, 10),
		}}}}
	}
	msg, err := t.Bot.SendMessage(ctx, req)
	if err != nil {
		return monitor.MessageRef{}, err
	}
	return monitor.MessageRef{ChatID: chat, MessageID: msg.MessageID}, nil
}

func (t *Telegram) Resolved(ctx context.Context, a monitor.Alert) error {
	chat := a.Message.ChatID
	if chat == 0 {
		chat = t.chat(a.Severity)
	}
	req := telegram.SendMessage{ChatID: chat, Text: monitor.ResolvedText(a)}
	if a.Message.MessageID != 0 {
		req.ReplyParameters = &telegram.ReplyParameters{MessageID: a.Message.MessageID, AllowSendingWithoutReply: true}
	}
	_, err := t.Bot.SendMessage(ctx, req)
	return err
}

// Escalate texts every on-call phone once. Failures are logged by position, never by number; it
// fails only when no SMS went out, so the next tick retries without paging anyone twice.
func (t *Telegram) Escalate(ctx context.Context, a monitor.Alert) error {
	text, sent := monitor.SMSText(a, t.AckTimeout), 0
	var errs []error
	for i, phone := range t.Phones {
		if err := t.SMS.SendSMS(ctx, phone, text); err != nil {
			t.Log.Error("escalation SMS failed", slog.Int("phone_index", i), slog.Int64("alert_id", a.ID), slog.Any("error", err))
			errs = append(errs, err)
			continue
		}
		sent++
	}
	t.Log.Info("escalation SMS sent", slog.Int64("alert_id", a.ID), slog.Int("sent", sent), slog.Int("phones", len(t.Phones)))
	if sent == 0 {
		return fmt.Errorf("no SMS sent: %w", errors.Join(errs...))
	}
	return nil
}

// Poll long-polls Telegram until ctx ends. Errors are logged and retried after retry.
func (t *Telegram) Poll(ctx context.Context, retry time.Duration) {
	for ctx.Err() == nil {
		if err := t.PollOnce(ctx); err != nil && ctx.Err() == nil {
			t.Log.Error("telegram poll failed", slog.Any("error", err))
			select {
			case <-ctx.Done():
			case <-time.After(retry):
			}
		}
	}
}

// PollOnce fetches one batch of updates, handles each and stores the next offset after each one,
// so a restart neither loses nor replays a press.
func (t *Telegram) PollOnce(ctx context.Context) error {
	var offset int64
	v, ok, err := t.Store.State(ctx, OffsetKey)
	if err != nil {
		return fmt.Errorf("read offset: %w", err)
	}
	if ok {
		if offset, err = strconv.ParseInt(v, 10, 64); err != nil {
			return fmt.Errorf("stored offset %q: %w", v, err)
		}
	}
	updates, err := t.Bot.GetUpdates(ctx, offset, longPoll)
	if err != nil {
		return fmt.Errorf("get updates: %w", err)
	}
	for _, u := range updates {
		if q := u.CallbackQuery; q != nil && q.Message != nil {
			if err := t.handle(ctx, *q); err != nil {
				return err
			}
		}
		if err := t.Store.SetState(ctx, OffsetKey, strconv.FormatInt(u.UpdateID+1, 10)); err != nil {
			return fmt.Errorf("store offset: %w", err)
		}
	}
	return nil
}

// handle answers one button press. Only presses in the on-call chat count. It fails only when the
// database did, so the offset is not advanced and the press is handled again.
func (t *Telegram) handle(ctx context.Context, q telegram.CallbackQuery) error {
	idText, isAck := strings.CutPrefix(q.Data, ackPrefix)
	id, err := strconv.ParseInt(idText, 10, 64)
	if !isAck || err != nil || q.Message.Chat.ID != t.OncallChatID {
		t.answer(ctx, q, "Unknown button.")
		return nil
	}
	a, acked, err := t.Store.AckAlert(ctx, id, who(q.From), t.Now())
	switch {
	case errors.Is(err, monitor.ErrNotFound):
		t.answer(ctx, q, "Unknown alert.")
		return nil
	case err != nil:
		return fmt.Errorf("ack alert %d: %w", id, err)
	case !acked:
		t.answer(ctx, q, "Already acknowledged by "+a.AckedBy+".")
		return nil
	}
	t.Log.Info("alert acknowledged", slog.Int64("alert_id", a.ID), slog.String("acked_by", a.AckedBy))
	if err := t.Bot.EditMessageText(ctx, q.Message.Chat.ID, q.Message.MessageID, monitor.AckedText(a, t.RunbookURL)); err != nil {
		t.Log.Error("edit acknowledged message failed", slog.Int64("alert_id", a.ID), slog.Any("error", err))
	}
	t.answer(ctx, q, "Acknowledged.")
	return nil
}

// answer stops the button's spinner; a failure is logged, not retried (the press is already handled).
func (t *Telegram) answer(ctx context.Context, q telegram.CallbackQuery, text string) {
	if err := t.Bot.AnswerCallbackQuery(ctx, q.ID, text); err != nil {
		t.Log.Error("answer callback failed", slog.Any("error", err))
	}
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

// BreachEventType is the repository_dispatch type .github/workflows/band-breach.yml listens for.
const BreachEventType = "band-breach"

// Dispatcher sends newly opened alerts to GitHub (band-breach.yml); it is the monitor.Dispatcher.
type Dispatcher struct {
	Client *github.Client
	Repo   string
}

var _ monitor.Dispatcher = Dispatcher{}

func (d Dispatcher) Dispatch(ctx context.Context, e monitor.BreachEvent) error {
	return d.Client.Dispatch(ctx, d.Repo, BreachEventType, e)
}

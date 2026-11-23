package monitor

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"
)

// Bot is the slice of the Telegram Bot API the monitor uses (adapter over internal/platform/telegram).
type Bot interface {
	// Send posts text to chatID, as a reply to replyTo when non-zero, with an Acknowledge button
	// carrying ackData when non-empty; it returns the message id.
	Send(ctx context.Context, chatID int64, text string, replyTo int64, ackData string) (int64, error)
	// Edit replaces a message's text and removes its buttons.
	Edit(ctx context.Context, chatID, messageID int64, text string) error
	Answer(ctx context.Context, callbackID, text string) error
	// Updates long-polls for updates with id ≥ offset.
	Updates(ctx context.Context, offset int64) ([]Update, error)
}

// Update is one Telegram update; Callback is nil for anything but a button press.
type Update struct {
	ID       int64
	Callback *Callback
}

// Callback is a button press.
type Callback struct {
	ID        string
	Data      string
	ChatID    int64
	MessageID int64
	From      string // Telegram @username, or the name when the user has none
}

// SMS sends one text message (Telbiz).
type SMS interface {
	SendSMS(ctx context.Context, phone, message string) error
}

// OffsetKey is the monitor_state key of the next Telegram update id.
const OffsetKey = "telegram.update_offset"

const ackPrefix = "ack:"

// Telegram is the production Sink: P1 to the on-call chat with an Acknowledge button, P2 to the P2
// chat, escalation by SMS. Poll handles the button presses.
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

func (t *Telegram) chat(s Severity) int64 {
	if s == P1 {
		return t.OncallChatID
	}
	return t.P2ChatID
}

func (t *Telegram) Opened(ctx context.Context, a Alert) (MessageRef, error) {
	chat, ack := t.chat(a.Severity), ""
	if a.Severity == P1 {
		ack = ackPrefix + strconv.FormatInt(a.ID, 10)
	}
	id, err := t.Bot.Send(ctx, chat, OpenedText(a, t.RunbookURL), 0, ack)
	if err != nil {
		return MessageRef{}, err
	}
	return MessageRef{ChatID: chat, MessageID: id}, nil
}

func (t *Telegram) Resolved(ctx context.Context, a Alert) error {
	chat := a.Message.ChatID
	if chat == 0 {
		chat = t.chat(a.Severity)
	}
	_, err := t.Bot.Send(ctx, chat, ResolvedText(a), a.Message.MessageID, "")
	return err
}

// Escalate texts every on-call phone once. Failures are logged by position, never by number; it
// fails only when no SMS went out, so the next tick retries without paging anyone twice.
func (t *Telegram) Escalate(ctx context.Context, a Alert) error {
	text, sent := SMSText(a, t.AckTimeout), 0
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
	updates, err := t.Bot.Updates(ctx, offset)
	if err != nil {
		return fmt.Errorf("get updates: %w", err)
	}
	for _, u := range updates {
		if u.Callback != nil {
			if err := t.handle(ctx, *u.Callback); err != nil {
				return err
			}
		}
		if err := t.Store.SetState(ctx, OffsetKey, strconv.FormatInt(u.ID+1, 10)); err != nil {
			return fmt.Errorf("store offset: %w", err)
		}
	}
	return nil
}

// handle answers one button press. Only presses in the on-call chat count. It fails only when the
// database did, so the offset is not advanced and the press is handled again.
func (t *Telegram) handle(ctx context.Context, cb Callback) error {
	idText, isAck := strings.CutPrefix(cb.Data, ackPrefix)
	id, err := strconv.ParseInt(idText, 10, 64)
	if !isAck || err != nil || cb.ChatID != t.OncallChatID {
		t.answer(ctx, cb, "Unknown button.")
		return nil
	}
	a, acked, err := t.Store.AckAlert(ctx, id, cb.From, t.Now())
	switch {
	case errors.Is(err, ErrNotFound):
		t.answer(ctx, cb, "Unknown alert.")
		return nil
	case err != nil:
		return fmt.Errorf("ack alert %d: %w", id, err)
	case !acked:
		t.answer(ctx, cb, "Already acknowledged by "+a.AckedBy+".")
		return nil
	}
	t.Log.Info("alert acknowledged", slog.Int64("alert_id", a.ID), slog.String("acked_by", a.AckedBy))
	if err := t.Bot.Edit(ctx, cb.ChatID, cb.MessageID, AckedText(a, t.RunbookURL)); err != nil {
		t.Log.Error("edit acknowledged message failed", slog.Int64("alert_id", a.ID), slog.Any("error", err))
	}
	t.answer(ctx, cb, "Acknowledged.")
	return nil
}

// answer stops the button's spinner; a failure is logged, not retried (the press is already handled).
func (t *Telegram) answer(ctx context.Context, cb Callback, text string) {
	if err := t.Bot.Answer(ctx, cb.ID, text); err != nil {
		t.Log.Error("answer callback failed", slog.Any("error", err))
	}
}

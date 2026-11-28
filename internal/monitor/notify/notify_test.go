package notify

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/monitor"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/telegram"
)

const (
	oncall int64 = -1001
	p2     int64 = -1002
)

var monday10 = time.Date(2026, 11, 23, 3, 0, 0, 0, time.UTC)

type fakeStore struct {
	state  map[string]string
	alerts map[int64]*monitor.Alert
	fail   map[string]error // method name → error
}

func newFakeStore() *fakeStore {
	return &fakeStore{state: map[string]string{}, alerts: map[int64]*monitor.Alert{}, fail: map[string]error{}}
}

func (s *fakeStore) AckAlert(_ context.Context, id int64, by string, now time.Time) (monitor.Alert, bool, error) {
	if err := s.fail["AckAlert"]; err != nil {
		return monitor.Alert{}, false, err
	}
	a := s.alerts[id]
	if a == nil {
		return monitor.Alert{}, false, monitor.ErrNotFound
	}
	if !a.AckedAt.IsZero() {
		return *a, false, nil
	}
	a.AckedAt, a.AckedBy = now, by
	return *a, true, nil
}

func (s *fakeStore) State(_ context.Context, key string) (string, bool, error) {
	v, ok := s.state[key]
	return v, ok, s.fail["State"]
}

func (s *fakeStore) SetState(_ context.Context, key, value string) error {
	if err := s.fail["SetState"]; err != nil {
		return err
	}
	s.state[key] = value
	return nil
}

type fakeBot struct {
	mu        sync.Mutex
	sent      []telegram.SendMessage
	edits     []string
	answers   []string
	updates   [][]telegram.Update
	offsets   []int64
	sendErr   error
	editErr   error
	answerErr error
	updErr    error
}

func (b *fakeBot) SendMessage(_ context.Context, m telegram.SendMessage) (telegram.Message, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.sendErr != nil {
		return telegram.Message{}, b.sendErr
	}
	b.sent = append(b.sent, m)
	return telegram.Message{MessageID: int64(100 + len(b.sent))}, nil
}

func (b *fakeBot) EditMessageText(_ context.Context, _, _ int64, text string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.edits = append(b.edits, text)
	return b.editErr
}

func (b *fakeBot) AnswerCallbackQuery(_ context.Context, _, text string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.answers = append(b.answers, text)
	return b.answerErr
}

func (b *fakeBot) GetUpdates(_ context.Context, offset int64, _ time.Duration) ([]telegram.Update, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.offsets = append(b.offsets, offset)
	if b.updErr != nil {
		return nil, b.updErr
	}
	if len(b.updates) == 0 {
		return nil, nil
	}
	u := b.updates[0]
	b.updates = b.updates[1:]
	return u, nil
}

type fakeSMS struct {
	phones []string
	fail   map[string]bool
}

func (f *fakeSMS) SendSMS(_ context.Context, phone, _ string) error {
	if f.fail[phone] {
		return errors.New("telbiz down")
	}
	f.phones = append(f.phones, phone)
	return nil
}

type rig struct {
	store *fakeStore
	bot   *fakeBot
	sms   *fakeSMS
	tg    *Telegram
	log   *bytes.Buffer
}

func newRig() *rig {
	r := &rig{store: newFakeStore(), bot: &fakeBot{}, sms: &fakeSMS{fail: map[string]bool{}}, log: &bytes.Buffer{}}
	r.tg = &Telegram{Bot: r.bot, SMS: r.sms, OncallChatID: oncall, P2ChatID: p2, Phones: []string{"2055550001", "2055550002"},
		RunbookURL: "https://runbook", AckTimeout: monitor.Default.AckTimeout, Store: r.store,
		Now: func() time.Time { return monday10 }, Log: slog.New(slog.NewTextHandler(r.log, nil))}
	return r
}

func p1Alert() monitor.Alert {
	return monitor.Alert{ID: 1, Rule: monitor.RuleWalletLedgerMismatch, Severity: monitor.P1, Summary: "2 wallets", OpenedAt: monday10}
}

func TestOpenedAndResolvedMessages(t *testing.T) {
	r := newRig()
	ctx := context.Background()

	// P1: on-call chat, with the Acknowledge button and the rule's playbook (T38).
	ref, err := r.tg.Opened(ctx, p1Alert())
	if err != nil || ref != (monitor.MessageRef{ChatID: oncall, MessageID: 101}) {
		t.Fatalf("P1 opened: %+v %v", ref, err)
	}
	m := r.bot.sent[0]
	if m.ChatID != oncall || !strings.Contains(m.Text, "2 wallets") || !strings.Contains(m.Text, "https://runbook") ||
		!strings.Contains(m.Text, "\nPlaybook: §4.2 wallet_ledger_mismatch\n") ||
		m.ReplyMarkup == nil || m.ReplyMarkup.InlineKeyboard[0][0].CallbackData != "ack:1" {
		t.Fatalf("P1 message: %+v", m)
	}

	// P2: its own chat, no button; a rule without a Playbooks section points at ops/monitor.md.
	a2 := monitor.Alert{ID: 2, Rule: monitor.RulePointsDayHigh, Severity: monitor.P2}
	if ref, err = r.tg.Opened(ctx, a2); err != nil || ref.ChatID != p2 || r.bot.sent[1].ReplyMarkup != nil ||
		!strings.Contains(r.bot.sent[1].Text, "\nPlaybook: ops/monitor.md points_day_high\n") {
		t.Fatalf("P2 opened: %+v %v %+v", ref, err, r.bot.sent[1])
	}

	// Resolved: a reply to the opening message, in the chat it went to.
	a := p1Alert()
	a.Message, a.ResolvedAt = monitor.MessageRef{ChatID: oncall, MessageID: 101}, monday10.Add(time.Hour)
	if err := r.tg.Resolved(ctx, a); err != nil {
		t.Fatal(err)
	}
	m = r.bot.sent[2]
	if m.ChatID != oncall || m.ReplyParameters == nil || m.ReplyParameters.MessageID != 101 || !strings.HasPrefix(m.Text, "Resolved") {
		t.Fatalf("resolved message: %+v", m)
	}

	// No opening message to reply to (log sink earlier, or a lost send): plain message to the severity's chat.
	if err := r.tg.Resolved(ctx, p1Alert()); err != nil {
		t.Fatal(err)
	}
	if m = r.bot.sent[3]; m.ChatID != oncall || m.ReplyParameters != nil {
		t.Fatalf("resolved without a message ref: %+v", m)
	}

	r.bot.sendErr = errors.New("boom")
	if _, err := r.tg.Opened(ctx, p1Alert()); !errors.Is(err, r.bot.sendErr) {
		t.Errorf("send failure: %v", err)
	}
}

func TestEscalatePerPhone(t *testing.T) {
	r := newRig()
	if err := r.tg.Escalate(context.Background(), p1Alert()); err != nil {
		t.Fatal(err)
	}
	if strings.Join(r.sms.phones, ",") != "2055550001,2055550002" {
		t.Fatalf("SMS sent to %v, want each phone once", r.sms.phones)
	}
	if strings.Contains(r.log.String(), "205555") {
		t.Error("a phone number reached the log")
	}
}

func TestEscalatePartialAndTotalFailure(t *testing.T) {
	r := newRig()
	ctx := context.Background()
	r.sms.fail = map[string]bool{"2055550001": true, "2055550002": true}
	if err := r.tg.Escalate(ctx, p1Alert()); err == nil || !strings.Contains(err.Error(), "no SMS sent") {
		t.Fatalf("all SMS failed: err = %v", err)
	}
	// One phone works: the escalation counts as done.
	r.sms.fail = map[string]bool{"2055550001": true}
	if err := r.tg.Escalate(ctx, p1Alert()); err != nil {
		t.Fatalf("partial: %v", err)
	}
	if strings.Join(r.sms.phones, ",") != "2055550002" {
		t.Fatalf("partial: sms %v", r.sms.phones)
	}
	if strings.Contains(r.log.String(), "205555") {
		t.Error("a phone number reached the log")
	}
}

func press(id int64, data string, chat int64) telegram.Update {
	return telegram.Update{UpdateID: id, CallbackQuery: &telegram.CallbackQuery{
		ID: "cb", Data: data, From: telegram.User{ID: 7, Username: "noy"}, Message: &telegram.Message{MessageID: 101, Chat: telegram.Chat{ID: chat}},
	}}
}

func TestAckViaCallback(t *testing.T) {
	r := newRig()
	r.store.alerts[1] = &monitor.Alert{ID: 1, Severity: monitor.P1, Rule: monitor.RuleWalletLedgerMismatch, OpenedAt: monday10}
	r.bot.updates = [][]telegram.Update{
		{{UpdateID: 40}, press(41, "ack:1", -999), press(42, "nonsense", oncall), press(43, "ack:9", oncall)},
		{press(44, "ack:1", oncall)},
		{press(45, "ack:1", oncall)},
	}
	ctx := context.Background()
	for range 3 {
		if err := r.tg.PollOnce(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if want := []int64{0, 44, 45}; len(r.bot.offsets) != 3 || r.bot.offsets[1] != want[1] || r.bot.offsets[2] != want[2] {
		t.Errorf("offsets asked: %v, want %v", r.bot.offsets, want)
	}
	if r.store.state[OffsetKey] != "46" {
		t.Errorf("stored offset %q", r.store.state[OffsetKey])
	}
	want := []string{"Unknown button.", "Unknown button.", "Unknown alert.", "Acknowledged.", "Already acknowledged by @noy."}
	if strings.Join(r.bot.answers, "|") != strings.Join(want, "|") {
		t.Errorf("answers %q, want %q", r.bot.answers, want)
	}
	if len(r.bot.edits) != 1 || !strings.Contains(r.bot.edits[0], "Acknowledged by @noy") {
		t.Errorf("edits %q", r.bot.edits)
	}
	if a := r.store.alerts[1]; a.AckedBy != "@noy" || !a.AckedAt.Equal(monday10) {
		t.Fatalf("ack: %+v", a)
	}
}

func TestPollErrors(t *testing.T) {
	boom := errors.New("boom")
	ctx := context.Background()
	r := newRig()
	r.store.fail["State"] = boom
	if err := r.tg.PollOnce(ctx); !errors.Is(err, boom) {
		t.Errorf("state: %v", err)
	}
	r.store.fail = map[string]error{}
	r.store.state[OffsetKey] = "x"
	if err := r.tg.PollOnce(ctx); err == nil {
		t.Error("bad stored offset accepted")
	}
	r.store.state[OffsetKey] = "7"
	r.bot.updErr = boom
	if err := r.tg.PollOnce(ctx); !errors.Is(err, boom) {
		t.Errorf("updates: %v", err)
	}
	r.bot.updErr = nil
	r.bot.updates = [][]telegram.Update{{press(7, "ack:1", oncall)}}
	r.store.alerts[1] = &monitor.Alert{ID: 1, Severity: monitor.P1}
	r.store.fail["AckAlert"] = boom
	if err := r.tg.PollOnce(ctx); !errors.Is(err, boom) || r.store.state[OffsetKey] != "7" {
		t.Errorf("ack failure: %v, offset %s (must not advance)", err, r.store.state[OffsetKey])
	}
	r.store.fail = map[string]error{"SetState": boom}
	r.bot.updates = [][]telegram.Update{{{UpdateID: 7}}}
	if err := r.tg.PollOnce(ctx); !errors.Is(err, boom) {
		t.Errorf("set offset: %v", err)
	}
	// Edit and answer failures do not undo the ack.
	r.store.fail = map[string]error{}
	r.bot.editErr, r.bot.answerErr = boom, boom
	r.bot.updates = [][]telegram.Update{{press(8, "ack:1", oncall)}}
	if err := r.tg.PollOnce(ctx); err != nil || r.store.alerts[1].AckedBy != "@noy" {
		t.Errorf("edit/answer failure: %v %+v", err, r.store.alerts[1])
	}
}

func TestPollLoopRetriesUntilCancelled(t *testing.T) {
	r := newRig()
	r.bot.updErr = errors.New("boom")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { r.tg.Poll(ctx, time.Millisecond); close(done) }()
	for {
		r.bot.mu.Lock()
		n := len(r.bot.offsets)
		r.bot.mu.Unlock()
		if n >= 3 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	<-done
}

// acked_by names the person who pressed: @username, else the first name, else the Telegram user id.
func TestAckedByNamesThePresser(t *testing.T) {
	for _, tc := range []struct {
		from telegram.User
		want string
	}{
		{telegram.User{ID: 1, Username: "noy"}, "@noy"},
		{telegram.User{ID: 1, FirstName: " Noy "}, "Noy"},
		{telegram.User{ID: 42}, "user 42"},
	} {
		r := newRig()
		r.store.alerts[1] = &monitor.Alert{ID: 1, Severity: monitor.P1, OpenedAt: monday10}
		u := press(1, "ack:1", oncall)
		u.CallbackQuery.From = tc.from
		r.bot.updates = [][]telegram.Update{{u}}
		if err := r.tg.PollOnce(context.Background()); err != nil {
			t.Fatal(err)
		}
		if got := r.store.alerts[1].AckedBy; got != tc.want {
			t.Errorf("%+v acked as %q, want %q", tc.from, got, tc.want)
		}
	}
}

// BreachEventType is a copy of what .github/workflows/band-breach.yml listens for.
func TestBreachEventTypeMatchesWorkflow(t *testing.T) {
	raw, err := os.ReadFile("../../../.github/workflows/band-breach.yml")
	if err != nil {
		t.Fatal(err)
	}
	if want := "types: [" + BreachEventType + "]"; !strings.Contains(string(raw), want) {
		t.Errorf("band-breach.yml does not contain %q", want)
	}
}

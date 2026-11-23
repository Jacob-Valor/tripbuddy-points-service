package monitor

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
)

// memStore is an in-memory Store; metrics are set by the test.
type memStore struct {
	mu      sync.Mutex
	metrics Metrics
	alerts  []Alert
	state   map[string]string
	fail    map[string]error // method name → error
}

func newMemStore() *memStore { return &memStore{state: map[string]string{}, fail: map[string]error{}} }

func (s *memStore) find(id int64) *Alert {
	for i := range s.alerts {
		if s.alerts[i].ID == id {
			return &s.alerts[i]
		}
	}
	return nil
}

func (s *memStore) Metrics(context.Context, Settings, time.Time) (Metrics, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.metrics, s.fail["Metrics"]
}

func (s *memStore) ActiveAlerts(context.Context) ([]Alert, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Alert
	for _, a := range s.alerts {
		if a.ResolvedAt.IsZero() || (!a.NotifiedAt.IsZero() && a.ResolveNotifiedAt.IsZero()) {
			out = append(out, a)
		}
	}
	return out, s.fail["ActiveAlerts"]
}

func (s *memStore) OpenAlert(_ context.Context, b Breach, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.fail["OpenAlert"]; err != nil {
		return false, err
	}
	for _, a := range s.alerts {
		if a.Fingerprint == b.Fingerprint && a.ResolvedAt.IsZero() {
			return false, nil
		}
	}
	s.alerts = append(s.alerts, Alert{ID: int64(len(s.alerts) + 1), Fingerprint: b.Fingerprint, Rule: b.Rule,
		Severity: b.Severity, Summary: b.Summary, OpenedAt: now, LastSeenAt: now})
	return true, nil
}

func (s *memStore) TouchAlert(_ context.Context, t Touch, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.find(t.ID)
	a.LastSeenAt, a.Summary = now, t.Summary
	return s.fail["TouchAlert"]
}

func (s *memStore) ResolveAlert(_ context.Context, id int64, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.find(id).ResolvedAt = now
	return s.fail["ResolveAlert"]
}

func (s *memStore) MarkNotified(_ context.Context, id int64, now time.Time, m MessageRef) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.find(id)
	a.NotifiedAt, a.Message = now, m
	return nil
}

func (s *memStore) MarkResolveNotified(_ context.Context, id int64, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.find(id).ResolveNotifiedAt = now
	return nil
}

func (s *memStore) MarkEscalated(_ context.Context, id int64, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.find(id).EscalatedAt = now
	return nil
}

func (s *memStore) AckAlert(_ context.Context, id int64, by string, now time.Time) (Alert, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.fail["AckAlert"]; err != nil {
		return Alert{}, false, err
	}
	a := s.find(id)
	if a == nil {
		return Alert{}, false, ErrNotFound
	}
	if !a.AckedAt.IsZero() {
		return *a, false, nil
	}
	a.AckedAt, a.AckedBy = now, by
	return *a, true, nil
}

func (s *memStore) State(_ context.Context, key string) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.state[key]
	return v, ok, s.fail["State"]
}

func (s *memStore) SetState(_ context.Context, key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.fail["SetState"]; err != nil {
		return err
	}
	s.state[key] = value
	return nil
}

type sent struct {
	chat, replyTo int64
	text, ack     string
}

// fakeBot records messages and serves queued updates.
type fakeBot struct {
	mu        sync.Mutex
	sent      []sent
	edits     []string
	answers   []string
	updates   [][]Update
	offsets   []int64
	sendErr   error
	editErr   error
	answerErr error
	updErr    error
}

func (b *fakeBot) Send(_ context.Context, chat int64, text string, replyTo int64, ack string) (int64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.sendErr != nil {
		return 0, b.sendErr
	}
	b.sent = append(b.sent, sent{chat: chat, replyTo: replyTo, text: text, ack: ack})
	return int64(100 + len(b.sent)), nil
}

func (b *fakeBot) Edit(_ context.Context, _, _ int64, text string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.edits = append(b.edits, text)
	return b.editErr
}

func (b *fakeBot) Answer(_ context.Context, _, text string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.answers = append(b.answers, text)
	return b.answerErr
}

func (b *fakeBot) Updates(_ context.Context, offset int64) ([]Update, error) {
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

type clock struct{ t time.Time }

func (c *clock) now() time.Time          { return c.t }
func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }

const (
	oncall int64 = -1001
	p2     int64 = -1002
)

type rig struct {
	store *memStore
	bot   *fakeBot
	sms   *fakeSMS
	clock *clock
	tg    *Telegram
	m     *Monitor
	log   *bytes.Buffer
}

func newRig(start time.Time) *rig {
	r := &rig{store: newMemStore(), bot: &fakeBot{}, sms: &fakeSMS{fail: map[string]bool{}}, clock: &clock{t: start}, log: &bytes.Buffer{}}
	log := slog.New(slog.NewTextHandler(r.log, nil))
	r.store.metrics = Metrics{LastEventAt: start}
	r.tg = &Telegram{Bot: r.bot, SMS: r.sms, OncallChatID: oncall, P2ChatID: p2, Phones: []string{"2055550001", "2055550002"},
		RunbookURL: "https://runbook", AckTimeout: Default.AckTimeout, Store: r.store, Now: r.clock.now, Log: log}
	r.m = &Monitor{Settings: Default, Store: r.store, Sink: r.tg, Now: r.clock.now, Log: log}
	return r
}

func (r *rig) tick(t *testing.T) {
	t.Helper()
	if err := r.m.Tick(context.Background()); err != nil {
		t.Fatalf("tick: %v", err)
	}
}

func TestOpenRepeatResolve(t *testing.T) {
	r := newRig(monday10)
	r.store.metrics.MismatchedWallets = 2
	r.tick(t)
	if len(r.bot.sent) != 1 || r.bot.sent[0].chat != oncall || r.bot.sent[0].ack != "ack:1" || !strings.Contains(r.bot.sent[0].text, "2 wallets") {
		t.Fatalf("opening message: %+v", r.bot.sent)
	}
	if a := r.store.alerts[0]; a.Message != (MessageRef{ChatID: oncall, MessageID: 101}) || a.NotifiedAt.IsZero() {
		t.Fatalf("alert after open: %+v", a)
	}

	// Still breached: last_seen_at moves, no second message.
	r.clock.advance(5 * time.Minute)
	r.store.metrics.MismatchedWallets = 3
	r.tick(t)
	if len(r.bot.sent) != 1 || len(r.store.alerts) != 1 {
		t.Fatalf("repeat sent a message or opened a second alert: %+v", r.bot.sent)
	}
	if a := r.store.alerts[0]; !a.LastSeenAt.Equal(r.clock.t) || !strings.Contains(a.Summary, "3 wallets") {
		t.Errorf("touch: %+v", a)
	}

	// Cleared: resolved, "resolved" message as a reply, once.
	r.clock.advance(5 * time.Minute)
	r.store.metrics.MismatchedWallets = 0
	r.tick(t)
	r.tick(t)
	if len(r.bot.sent) != 2 || r.bot.sent[1].replyTo != 101 || r.bot.sent[1].chat != oncall || !strings.HasPrefix(r.bot.sent[1].text, "Resolved") {
		t.Fatalf("resolved message: %+v", r.bot.sent)
	}
	if a := r.store.alerts[0]; !a.ResolvedAt.Equal(r.clock.t) || a.ResolveNotifiedAt.IsZero() || !a.EscalatedAt.IsZero() {
		t.Errorf("alert after resolve: %+v", a)
	}

	// Breached again: a new alert and a new message.
	r.store.metrics.MismatchedWallets = 1
	r.tick(t)
	if len(r.store.alerts) != 2 || len(r.bot.sent) != 3 || r.bot.sent[2].ack != "ack:2" {
		t.Fatalf("reopen: %+v", r.bot.sent)
	}
}

func TestAckViaCallback(t *testing.T) {
	r := newRig(monday10)
	r.store.metrics.MismatchedWallets = 1
	r.tick(t)
	press := func(id int64, data string, chat int64) Update {
		return Update{ID: id, Callback: &Callback{ID: "cb", Data: data, ChatID: chat, MessageID: 101, From: "@noy"}}
	}
	r.bot.updates = [][]Update{
		{{ID: 40}, press(41, "ack:1", -999), press(42, "nonsense", oncall), press(43, "ack:9", oncall)},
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
	a := r.store.alerts[0]
	if a.AckedBy != "@noy" || !a.AckedAt.Equal(monday10) {
		t.Fatalf("ack: %+v", a)
	}
	// Acknowledged: no SMS after the timeout.
	r.clock.advance(time.Hour)
	r.tick(t)
	if len(r.sms.phones) != 0 {
		t.Errorf("SMS after ack: %v", r.sms.phones)
	}
}

func TestEscalationOncePerPhone(t *testing.T) {
	r := newRig(monday10)
	r.store.metrics.MismatchedWallets = 1
	r.tick(t)
	r.clock.advance(Default.AckTimeout - time.Second)
	r.tick(t)
	if len(r.sms.phones) != 0 {
		t.Fatalf("SMS before the timeout: %v", r.sms.phones)
	}
	r.clock.advance(time.Second)
	r.tick(t)
	r.clock.advance(time.Hour)
	r.tick(t)
	if strings.Join(r.sms.phones, ",") != "2055550001,2055550002" {
		t.Fatalf("SMS sent to %v, want each phone once", r.sms.phones)
	}
	if a := r.store.alerts[0]; !a.EscalatedAt.Equal(monday10.Add(Default.AckTimeout)) {
		t.Errorf("escalated_at %v", a.EscalatedAt)
	}
	if strings.Contains(r.log.String(), "205555") {
		t.Error("a phone number reached the log")
	}
}

func TestEscalationPartialAndTotalFailure(t *testing.T) {
	r := newRig(monday10)
	r.store.metrics.MismatchedWallets = 1
	r.tick(t)
	r.clock.advance(Default.AckTimeout)
	r.sms.fail = map[string]bool{"2055550001": true, "2055550002": true}
	if err := r.m.Tick(context.Background()); err == nil || !strings.Contains(err.Error(), "no SMS sent") {
		t.Fatalf("all SMS failed: err = %v", err)
	}
	if !r.store.alerts[0].EscalatedAt.IsZero() {
		t.Fatal("escalated with no SMS sent")
	}
	// One phone works: escalated, the failed one is not retried.
	r.sms.fail = map[string]bool{"2055550001": true}
	r.tick(t)
	r.sms.fail = nil
	r.tick(t)
	if strings.Join(r.sms.phones, ",") != "2055550002" || r.store.alerts[0].EscalatedAt.IsZero() {
		t.Fatalf("partial: sms %v alert %+v", r.sms.phones, r.store.alerts[0])
	}
	if strings.Contains(r.log.String(), "205555") || !strings.Contains(r.log.String(), "phone_index=0") {
		t.Error("failures must be logged by position, never by number")
	}
}

func TestP2HeldOutsideWindow(t *testing.T) {
	night := lao(2026, 11, 23, 20, 0) // Monday 20:00 Lao
	r := newRig(night)
	r.store.metrics.EarnToday = 5000
	r.tick(t)
	if len(r.bot.sent) != 0 || len(r.store.alerts) != 1 {
		t.Fatalf("P2 sent at night: %+v", r.bot.sent)
	}
	// Still open at 08:00 Tuesday: sent to the P2 chat, without a button, and never escalated.
	r.clock.t = lao(2026, 11, 24, 8, 0)
	r.store.metrics.LastEventAt = r.clock.t
	r.tick(t)
	if len(r.bot.sent) != 1 || r.bot.sent[0].chat != p2 || r.bot.sent[0].ack != "" {
		t.Fatalf("P2 at 08:00: %+v", r.bot.sent)
	}
	if len(r.sms.phones) != 0 {
		t.Errorf("P2 escalated: %v", r.sms.phones)
	}

	// A P2 that clears before the window opens is never sent.
	r2 := newRig(night)
	r2.store.metrics.EarnToday = 5000
	r2.tick(t)
	r2.clock.advance(time.Hour)
	r2.store.metrics.EarnToday = 0
	r2.tick(t)
	r2.clock.t = lao(2026, 11, 24, 9, 0)
	r2.store.metrics.LastEventAt = r2.clock.t
	r2.tick(t)
	if len(r2.bot.sent) != 0 {
		t.Errorf("cleared P2 was sent: %+v", r2.bot.sent)
	}
}

func TestStallLeftOpenOvernight(t *testing.T) {
	r := newRig(lao(2026, 11, 23, 22, 0))
	r.store.metrics.LastEventAt = r.clock.t.Add(-3 * time.Hour)
	r.tick(t)
	r.clock.t = lao(2026, 11, 23, 23, 30)
	r.tick(t)
	if len(r.store.alerts) != 1 || !r.store.alerts[0].ResolvedAt.IsZero() {
		t.Fatalf("stall resolved outside its hours: %+v", r.store.alerts)
	}
}

func TestTickErrors(t *testing.T) {
	boom := errors.New("boom")
	for _, method := range []string{"Metrics", "ActiveAlerts", "OpenAlert", "TouchAlert", "ResolveAlert"} {
		t.Run(method, func(t *testing.T) {
			r := newRig(monday10)
			// An open alert to touch and one to resolve.
			r.store.alerts = []Alert{
				{ID: 1, Fingerprint: RuleWalletLedgerMismatch, Rule: RuleWalletLedgerMismatch, Severity: P1, OpenedAt: monday10, NotifiedAt: monday10},
				{ID: 2, Fingerprint: RulePointsDayHigh, Rule: RulePointsDayHigh, Severity: P2, OpenedAt: monday10, NotifiedAt: monday10},
			}
			r.store.metrics.MismatchedWallets, r.store.metrics.EarnSpikeWindow = 1, 5000
			r.store.fail[method] = boom
			if err := r.m.Tick(context.Background()); !errors.Is(err, boom) {
				t.Fatalf("err = %v", err)
			}
		})
	}
	r := newRig(monday10)
	r.store.metrics.MismatchedWallets = 1
	r.bot.sendErr = boom
	if err := r.m.Tick(context.Background()); !errors.Is(err, boom) {
		t.Fatalf("send failure: %v", err)
	}
	if !r.store.alerts[0].NotifiedAt.IsZero() {
		t.Fatal("marked notified after a failed send")
	}
	r.bot.sendErr = nil
	r.tick(t)
	if len(r.bot.sent) != 1 {
		t.Fatalf("not retried on the next tick: %+v", r.bot.sent)
	}
	r.store.metrics.MismatchedWallets = 0
	r.bot.sendErr = boom
	if err := r.m.Tick(context.Background()); !errors.Is(err, boom) {
		t.Fatalf("resolved send failure: %v", err)
	}
}

func TestPollErrors(t *testing.T) {
	boom := errors.New("boom")
	ctx := context.Background()
	r := newRig(monday10)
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
	r.bot.updates = [][]Update{{{ID: 7, Callback: &Callback{Data: "ack:1", ChatID: oncall}}}}
	r.store.alerts = []Alert{{ID: 1, Severity: P1}}
	r.store.fail["AckAlert"] = boom
	if err := r.tg.PollOnce(ctx); !errors.Is(err, boom) || r.store.state[OffsetKey] != "7" {
		t.Errorf("ack failure: %v, offset %s (must not advance)", err, r.store.state[OffsetKey])
	}
	r.store.fail = map[string]error{"SetState": boom}
	r.bot.updates = [][]Update{{{ID: 7}}}
	if err := r.tg.PollOnce(ctx); !errors.Is(err, boom) {
		t.Errorf("set offset: %v", err)
	}
	// Edit and answer failures are logged; the ack stands.
	r.store.fail = map[string]error{}
	r.bot.editErr, r.bot.answerErr = boom, boom
	r.bot.updates = [][]Update{{{ID: 8, Callback: &Callback{Data: "ack:1", ChatID: oncall, From: "@a"}}}}
	if err := r.tg.PollOnce(ctx); err != nil || r.store.alerts[0].AckedBy != "@a" {
		t.Errorf("edit/answer failure: %v %+v", err, r.store.alerts[0])
	}
	if !strings.Contains(r.log.String(), "edit acknowledged message failed") || !strings.Contains(r.log.String(), "answer callback failed") {
		t.Error("edit/answer failures not logged")
	}
}

func TestPollLoopRetriesUntilCancelled(t *testing.T) {
	r := newRig(monday10)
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

func TestRun(t *testing.T) {
	r := newRig(monday10)
	r.m.Sink = LogSink{Log: r.m.Log}
	r.m.Settings.Interval = time.Millisecond
	r.store.metrics.MismatchedWallets = 1
	ctx, cancel := context.WithCancel(context.Background())
	ticks := 0
	err := r.m.Run(ctx, func(context.Context) error {
		ticks++
		switch ticks {
		case 2:
			r.store.fail["Metrics"] = errors.New("db down") // logged, Run goes on
		case 3:
			cancel()
		}
		return nil
	})
	if err != nil || ticks != 3 {
		t.Fatalf("Run = %v after %d checks", err, ticks)
	}
	if !strings.Contains(r.log.String(), "monitor tick failed") || !strings.Contains(r.log.String(), "ALERT") {
		t.Errorf("log: %s", r.log.String())
	}
	lost := errors.New("lock lost")
	if err := r.m.Run(context.Background(), func(context.Context) error { return lost }); !errors.Is(err, lost) {
		t.Errorf("Run with lost lock = %v", err)
	}
	// Shutdown racing the ticker: a check that fails on the cancelled context is a clean stop.
	cctx, cancelled := context.WithCancel(context.Background())
	cancelled()
	if err := r.m.Run(cctx, func(ctx context.Context) error { return ctx.Err() }); err != nil {
		t.Errorf("Run after shutdown = %v", err)
	}
}

func TestLogSink(t *testing.T) {
	var buf bytes.Buffer
	r := newRig(monday10)
	r.m.Sink = LogSink{Log: slog.New(slog.NewTextHandler(&buf, nil))}
	r.store.metrics.MismatchedWallets = 1
	r.tick(t)
	r.clock.advance(Default.AckTimeout)
	r.tick(t)
	r.store.metrics.MismatchedWallets = 0
	r.tick(t)
	out := buf.String()
	for _, w := range []string{"msg=ALERT ", "rule=wallet_ledger_mismatch", "NOT ACKNOWLEDGED", "ALERT RESOLVED"} {
		if !strings.Contains(out, w) {
			t.Errorf("log sink output lacks %q:\n%s", w, out)
		}
	}
	if a := r.store.alerts[0]; a.Message != (MessageRef{}) || a.EscalatedAt.IsZero() || a.ResolveNotifiedAt.IsZero() {
		t.Errorf("alert %+v", a)
	}
}

type fakeDispatcher struct {
	events []BreachEvent
	err    error
}

func (f *fakeDispatcher) Dispatch(_ context.Context, e BreachEvent) error {
	f.events = append(f.events, e)
	return f.err
}

func TestDispatchOnOpenOnly(t *testing.T) {
	r := newRig(monday10)
	d := &fakeDispatcher{}
	r.m.Dispatch = d
	r.store.metrics.MismatchedWallets = 2
	r.tick(t)
	if len(d.events) != 1 || len(r.bot.sent) != 1 {
		t.Fatalf("open: %d dispatches, %d pages", len(d.events), len(r.bot.sent))
	}
	want := BreachEvent{Rule: RuleWalletLedgerMismatch, Severity: P1, Fingerprint: RuleWalletLedgerMismatch,
		Summary: "2 wallets disagree with the ledger (run `/reconcile`).", OpenedAt: monday10}
	if d.events[0] != want {
		t.Errorf("event %+v, want %+v", d.events[0], want)
	}
	// Repeat: no dispatch. Resolve and reopen: a new alert, a new dispatch.
	r.clock.advance(5 * time.Minute)
	r.tick(t)
	if len(d.events) != 1 {
		t.Fatalf("repeat dispatched: %d", len(d.events))
	}
	r.store.metrics.MismatchedWallets = 0
	r.tick(t)
	r.store.metrics.MismatchedWallets = 1
	r.tick(t)
	if len(d.events) != 2 {
		t.Fatalf("reopen: %d dispatches", len(d.events))
	}

	// The insert found the fingerprint already open (OpenAlert false): not a new alert, no dispatch.
	r2 := newRig(monday10)
	d2 := &fakeDispatcher{}
	r2.m.Dispatch, r2.m.Store = d2, alreadyOpen{r2.store}
	r2.store.metrics.MismatchedWallets = 1
	r2.tick(t)
	if len(d2.events) != 0 {
		t.Errorf("dispatched an alert the store did not open: %+v", d2.events)
	}
}

// alreadyOpen is a store whose insert always finds the alert already open.
type alreadyOpen struct{ *memStore }

func (alreadyOpen) OpenAlert(context.Context, Breach, time.Time) (bool, error) { return false, nil }

func TestDispatchFailureIsAWarning(t *testing.T) {
	r := newRig(monday10)
	r.m.Dispatch = &fakeDispatcher{err: errors.New("github down")}
	r.store.metrics.MismatchedWallets = 1
	r.tick(t) // no error: dispatch never fails the tick
	if len(r.bot.sent) != 1 {
		t.Fatalf("page not sent: %+v", r.bot.sent)
	}
	if !strings.Contains(r.log.String(), "level=WARN msg=\"breach dispatch failed\"") || !strings.Contains(r.log.String(), "github down") {
		t.Errorf("log: %s", r.log.String())
	}
}

func TestBreachEventWithholdsSubject(t *testing.T) {
	res := Default.Evaluate(monday10, Metrics{LastEventAt: monday10, CappedDays: map[string][]time.Time{
		"secret-user-77": {date(2026, 11, 20), date(2026, 11, 21), date(2026, 11, 22)},
		"other-user":     {date(2026, 11, 20), date(2026, 11, 21), date(2026, 11, 22)},
	}})
	if len(res.Breaches) != 2 {
		t.Fatalf("breaches %+v", res.Breaches)
	}
	a, b := res.Breaches[0].Event(monday10), res.Breaches[1].Event(monday10)
	for _, e := range []BreachEvent{a, b} {
		if strings.Contains(e.Fingerprint+e.Summary, "user") && !strings.Contains(e.Summary, "A user") {
			t.Errorf("subject in event %+v", e)
		}
		if strings.Contains(e.Fingerprint+e.Summary, "secret-user-77") || strings.Contains(e.Fingerprint+e.Summary, "other-user") {
			t.Errorf("user id in event %+v", e)
		}
		if !strings.HasPrefix(e.Fingerprint, RuleCapStreak+":") || len(e.Fingerprint) != len(RuleCapStreak)+13 || e.Severity != P2 {
			t.Errorf("event %+v", e)
		}
	}
	if a.Fingerprint == b.Fingerprint {
		t.Error("two users share one public fingerprint")
	}
	if again := res.Breaches[0].Event(monday10.Add(time.Hour)); again.Fingerprint != a.Fingerprint {
		t.Error("public fingerprint is not stable")
	}
	if !strings.Contains(res.Breaches[0].Summary, "secret-user-77") && !strings.Contains(res.Breaches[1].Summary, "secret-user-77") {
		t.Error("the on-call summary lost the user id")
	}
}

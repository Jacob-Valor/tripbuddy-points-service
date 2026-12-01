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

func (s *memStore) ResolveStaleAlert(_ context.Context, id int64, seenBefore, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.find(id)
	if !a.ResolvedAt.IsZero() || !a.LastSeenAt.Before(seenBefore) {
		return false, nil
	}
	a.ResolvedAt = now
	return true, nil
}

func (s *memStore) openByFingerprint(fp string) *Alert {
	for i := range s.alerts {
		if s.alerts[i].Fingerprint == fp && s.alerts[i].ResolvedAt.IsZero() {
			return &s.alerts[i]
		}
	}
	return nil
}

func (s *memStore) FireExternal(_ context.Context, b Breach, now time.Time) (int64, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.fail["FireExternal"]; err != nil {
		return 0, false, err
	}
	if a := s.openByFingerprint(b.Fingerprint); a != nil {
		a.LastSeenAt, a.Summary = now, b.Summary
		return a.ID, false, nil
	}
	id := int64(len(s.alerts) + 1)
	s.alerts = append(s.alerts, Alert{ID: id, Fingerprint: b.Fingerprint, Rule: b.Rule,
		Severity: b.Severity, Summary: b.Summary, OpenedAt: now, LastSeenAt: now})
	return id, true, nil
}

func (s *memStore) ResolveExternal(_ context.Context, rule, fp string, now time.Time) (int64, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.openByFingerprint(fp)
	if a == nil || a.Rule != rule {
		return 0, false, nil
	}
	a.ResolvedAt, a.LastSeenAt = now, now
	return a.ID, true, nil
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

const chat int64 = -1001 // where fakeSink says it sent an opening message

type fakeSink struct {
	opened, resolved, escalated []Alert
	openErr, resolveErr         error
	escalateErr                 error
}

func (s *fakeSink) Opened(_ context.Context, a Alert) (MessageRef, error) {
	if s.openErr != nil {
		return MessageRef{}, s.openErr
	}
	s.opened = append(s.opened, a)
	return MessageRef{ChatID: chat, MessageID: int64(100 + len(s.opened))}, nil
}

func (s *fakeSink) Resolved(_ context.Context, a Alert) error {
	if s.resolveErr != nil {
		return s.resolveErr
	}
	s.resolved = append(s.resolved, a)
	return nil
}

func (s *fakeSink) Escalate(_ context.Context, a Alert) error {
	if s.escalateErr != nil {
		return s.escalateErr
	}
	s.escalated = append(s.escalated, a)
	return nil
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time          { return c.t }
func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }

type rig struct {
	store *memStore
	sink  *fakeSink
	clock *clock
	m     *Monitor
}

func newRig(start time.Time) *rig {
	r := &rig{store: newMemStore(), sink: &fakeSink{}, clock: &clock{t: start}}
	r.store.metrics = Metrics{LastEventAt: start}
	r.m = &Monitor{Settings: Default, Store: r.store, Sink: r.sink, Now: r.clock.now, Log: slog.New(slog.DiscardHandler)}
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
	if len(r.sink.opened) != 1 || r.sink.opened[0].Severity != P1 || !strings.Contains(r.sink.opened[0].Summary, "2 wallets") {
		t.Fatalf("opening message: %+v", r.sink.opened)
	}
	if a := r.store.alerts[0]; a.Message != (MessageRef{ChatID: chat, MessageID: 101}) || a.NotifiedAt.IsZero() {
		t.Fatalf("alert after open: %+v", a)
	}

	// Still breached: last_seen_at moves, no second message.
	r.clock.advance(5 * time.Minute)
	r.store.metrics.MismatchedWallets = 3
	r.tick(t)
	if len(r.sink.opened) != 1 || len(r.store.alerts) != 1 {
		t.Fatalf("repeat sent a message or opened a second alert: %+v", r.sink.opened)
	}
	if a := r.store.alerts[0]; !a.LastSeenAt.Equal(r.clock.t) || !strings.Contains(a.Summary, "3 wallets") {
		t.Errorf("touch: %+v", a)
	}

	// Cleared: resolved, "resolved" message for the opening message, once.
	r.clock.advance(5 * time.Minute)
	r.store.metrics.MismatchedWallets = 0
	r.tick(t)
	r.tick(t)
	if len(r.sink.resolved) != 1 || r.sink.resolved[0].Message != (MessageRef{ChatID: chat, MessageID: 101}) {
		t.Fatalf("resolved message: %+v", r.sink.resolved)
	}
	if a := r.store.alerts[0]; !a.ResolvedAt.Equal(r.clock.t) || a.ResolveNotifiedAt.IsZero() || !a.EscalatedAt.IsZero() {
		t.Errorf("alert after resolve: %+v", a)
	}

	// Breached again: a new alert and a new message.
	r.store.metrics.MismatchedWallets = 1
	r.tick(t)
	if len(r.store.alerts) != 2 || len(r.sink.opened) != 2 || r.sink.opened[1].ID != 2 {
		t.Fatalf("reopen: %+v", r.sink.opened)
	}
}

func TestEscalationOnce(t *testing.T) {
	r := newRig(monday10)
	r.store.metrics.MismatchedWallets = 1
	r.tick(t)
	r.clock.advance(Default.AckTimeout - time.Second)
	r.tick(t)
	if len(r.sink.escalated) != 0 {
		t.Fatalf("escalated before the timeout: %v", r.sink.escalated)
	}
	r.clock.advance(time.Second)
	r.tick(t)
	r.clock.advance(time.Hour)
	r.tick(t)
	if len(r.sink.escalated) != 1 {
		t.Fatalf("escalated %d times, want once", len(r.sink.escalated))
	}
	if a := r.store.alerts[0]; !a.EscalatedAt.Equal(monday10.Add(Default.AckTimeout)) {
		t.Errorf("escalated_at %v", a.EscalatedAt)
	}
}

func TestEscalationFailureIsRetried(t *testing.T) {
	r := newRig(monday10)
	r.store.metrics.MismatchedWallets = 1
	r.tick(t)
	r.clock.advance(Default.AckTimeout)
	boom := errors.New("no SMS sent")
	r.sink.escalateErr = boom
	if err := r.m.Tick(context.Background()); !errors.Is(err, boom) {
		t.Fatalf("failed escalation: err = %v", err)
	}
	if !r.store.alerts[0].EscalatedAt.IsZero() {
		t.Fatal("escalated although the sink failed")
	}
	r.sink.escalateErr = nil
	r.tick(t)
	if len(r.sink.escalated) != 1 || r.store.alerts[0].EscalatedAt.IsZero() {
		t.Fatalf("not retried: %d escalations, alert %+v", len(r.sink.escalated), r.store.alerts[0])
	}
}

func TestAcknowledgedAlertIsNotEscalated(t *testing.T) {
	r := newRig(monday10)
	r.store.metrics.MismatchedWallets = 1
	r.tick(t)
	if _, acked, err := r.store.AckAlert(context.Background(), 1, "@noy", monday10); err != nil || !acked {
		t.Fatalf("ack: %v %v", acked, err)
	}
	r.clock.advance(time.Hour)
	r.tick(t)
	if len(r.sink.escalated) != 0 {
		t.Errorf("escalated after ack: %v", r.sink.escalated)
	}
}

func TestP2HeldOutsideWindow(t *testing.T) {
	night := lao(2026, 11, 23, 20, 0) // Monday 20:00 Lao
	r := newRig(night)
	r.store.metrics.EarnToday = 5000
	r.tick(t)
	if len(r.sink.opened) != 0 || len(r.store.alerts) != 1 {
		t.Fatalf("P2 sent at night: %+v", r.sink.opened)
	}
	// Still open at 08:00 Tuesday: sent, and never escalated.
	r.clock.t = lao(2026, 11, 24, 8, 0)
	r.store.metrics.LastEventAt = r.clock.t
	r.tick(t)
	if len(r.sink.opened) != 1 || r.sink.opened[0].Severity != P2 {
		t.Fatalf("P2 at 08:00: %+v", r.sink.opened)
	}
	if len(r.sink.escalated) != 0 {
		t.Errorf("P2 escalated: %v", r.sink.escalated)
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
	if len(r2.sink.opened) != 0 || len(r2.sink.resolved) != 0 {
		t.Errorf("cleared P2 was sent: %+v %+v", r2.sink.opened, r2.sink.resolved)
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
	r.sink.openErr = boom
	if err := r.m.Tick(context.Background()); !errors.Is(err, boom) {
		t.Fatalf("send failure: %v", err)
	}
	if !r.store.alerts[0].NotifiedAt.IsZero() {
		t.Fatal("marked notified after a failed send")
	}
	r.sink.openErr = nil
	r.tick(t)
	if len(r.sink.opened) != 1 {
		t.Fatalf("not retried on the next tick: %+v", r.sink.opened)
	}
	r.store.metrics.MismatchedWallets = 0
	r.sink.resolveErr = boom
	if err := r.m.Tick(context.Background()); !errors.Is(err, boom) {
		t.Fatalf("resolved send failure: %v", err)
	}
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
	for _, w := range []string{"msg=ALERT ", "rule=wallet_ledger_mismatch", `playbook="§4.2 wallet_ledger_mismatch"`, "NOT ACKNOWLEDGED", "ALERT RESOLVED"} {
		if !strings.Contains(out, w) {
			t.Errorf("log sink output lacks %q:\n%s", w, out)
		}
	}
	if a := r.store.alerts[0]; a.Message != (MessageRef{}) || a.EscalatedAt.IsZero() || a.ResolveNotifiedAt.IsZero() {
		t.Errorf("alert %+v", a)
	}
}

type fakeDispatcher struct{ events []BreachEvent }

func (f *fakeDispatcher) Dispatch(_ context.Context, e BreachEvent) error {
	f.events = append(f.events, e)
	return nil
}

func TestDispatchOnOpenOnly(t *testing.T) {
	r := newRig(monday10)
	d := &fakeDispatcher{}
	r.m.Dispatch = d
	r.store.metrics.MismatchedWallets = 2
	r.tick(t)
	if len(d.events) != 1 || len(r.sink.opened) != 1 {
		t.Fatalf("open: %d dispatches, %d pages", len(d.events), len(r.sink.opened))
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

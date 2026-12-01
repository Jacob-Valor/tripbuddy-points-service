package monitor

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"time"
)

// ErrNotFound is returned by notify.Store.AckAlert for an unknown alert id.
var ErrNotFound = errors.New("alert not found")

// Store is what Tick needs from the database (implemented by internal/monitor/pgrepo; the
// Acknowledge side is notify.Store).
type Store interface {
	Metrics(ctx context.Context, s Settings, now time.Time) (Metrics, error)
	// ActiveAlerts returns open alerts and resolved ones whose "resolved" message is still owed.
	ActiveAlerts(ctx context.Context) ([]Alert, error)
	// OpenAlert inserts an alert and reports whether it did: false when one with the same
	// fingerprint is already open.
	OpenAlert(ctx context.Context, b Breach, now time.Time) (bool, error)
	TouchAlert(ctx context.Context, t Touch, now time.Time) error
	ResolveAlert(ctx context.Context, id int64, now time.Time) error
	// ResolveStaleAlert resolves an open alert only if it was last seen before seenBefore (a report
	// may have touched it since ActiveAlerts) and reports whether it did.
	ResolveStaleAlert(ctx context.Context, id int64, seenBefore, now time.Time) (bool, error)
	MarkNotified(ctx context.Context, id int64, now time.Time, msg MessageRef) error
	MarkResolveNotified(ctx context.Context, id int64, now time.Time) error
	MarkEscalated(ctx context.Context, id int64, now time.Time) error
}

type Sink interface {
	// Opened announces an alert and returns where the message went (zero if nowhere to edit later).
	Opened(ctx context.Context, a Alert) (MessageRef, error)
	Resolved(ctx context.Context, a Alert) error
	// Escalate pages on-call outside the chat; nil when at least one page went out.
	Escalate(ctx context.Context, a Alert) error
}

// BreachEvent is what leaves the service when an alert opens (GitHub repository_dispatch, which
// starts .github/workflows/band-breach.yml): no user ids, no secrets.
type BreachEvent struct {
	Rule     string   `json:"rule"`
	Severity Severity `json:"severity"`
	// Fingerprint is the rule, plus a short hash of the full fingerprint for per-user rules, so
	// the workflow can dedupe without learning the user id.
	Fingerprint string    `json:"fingerprint"`
	Summary     string    `json:"summary"`
	OpenedAt    time.Time `json:"opened_at"`
}

func (b Breach) Event(openedAt time.Time) BreachEvent {
	fp := b.Rule
	if b.Subject != "" {
		sum := sha256.Sum256([]byte(b.Fingerprint))
		fp += ":" + hex.EncodeToString(sum[:6])
	}
	return BreachEvent{Rule: b.Rule, Severity: b.Severity, Fingerprint: fp, Summary: b.PublicSummary, OpenedAt: openedAt.UTC()}
}

// Dispatcher reports newly opened alerts outside the paging path (band-breach intent loop).
type Dispatcher interface {
	Dispatch(ctx context.Context, e BreachEvent) error
}

type Monitor struct {
	Settings Settings
	Store    Store
	Sink     Sink
	// Dispatch is optional (nil: no dispatch). It runs after the tick's pages went out, and a
	// failure is only logged.
	Dispatch Dispatcher
	Now      func() time.Time
	Log      *slog.Logger
}

// Tick evaluates the rules once, updates the alert rows and sends what is owed. A failed delivery
// is logged and retried on the next tick; the other deliveries still go out.
func (m *Monitor) Tick(ctx context.Context) error {
	now := m.Now()
	metrics, err := m.Store.Metrics(ctx, m.Settings, now)
	if err != nil {
		return fmt.Errorf("metrics: %w", err)
	}
	result := m.Settings.Evaluate(now, metrics)
	active, err := m.Store.ActiveAlerts(ctx)
	if err != nil {
		return fmt.Errorf("active alerts: %w", err)
	}
	staleBefore := now.Add(-m.Settings.ExternalStaleAfter)
	changes := Sync(result, active, staleBefore)
	var opened []Breach
	for _, b := range changes.Open {
		ok, err := m.Store.OpenAlert(ctx, b, now)
		if err != nil {
			return fmt.Errorf("open alert %s: %w", b.Fingerprint, err)
		}
		if ok {
			opened = append(opened, b)
		}
		m.Log.Warn("alert opened", slog.String("fingerprint", b.Fingerprint), slog.String("severity", string(b.Severity)))
	}
	for _, t := range changes.Touch {
		if err := m.Store.TouchAlert(ctx, t, now); err != nil {
			return fmt.Errorf("touch alert %d: %w", t.ID, err)
		}
	}
	for _, id := range changes.Resolve {
		if err := m.Store.ResolveAlert(ctx, id, now); err != nil {
			return fmt.Errorf("resolve alert %d: %w", id, err)
		}
		m.Log.Info("alert resolved", slog.Int64("alert_id", id))
	}
	for _, id := range changes.Stale {
		ok, err := m.Store.ResolveStaleAlert(ctx, id, staleBefore, now)
		if err != nil {
			return fmt.Errorf("resolve stale alert %d: %w", id, err)
		}
		if ok {
			m.Log.Warn("alert resolved: no longer reported", slog.Int64("alert_id", id))
		}
	}

	if active, err = m.Store.ActiveAlerts(ctx); err != nil {
		return fmt.Errorf("active alerts: %w", err)
	}
	var errs []error
	for _, d := range m.Settings.Deliveries(now, active) {
		if err := m.deliver(ctx, d, now); err != nil {
			m.Log.Error("alert delivery failed", slog.Int64("alert_id", d.Alert.ID), slog.String("action", d.Action.String()), slog.Any("error", err))
			errs = append(errs, err)
		}
	}
	m.dispatch(ctx, opened, now)
	m.Log.Info("monitor tick", slog.Int("breaches", len(result.Breaches)), slog.Int("opened", len(changes.Open)), slog.Int("resolved", len(changes.Resolve)))
	return errors.Join(errs...)
}

// dispatch reports each newly opened alert; a failure is a warning and is not retried (the alert
// itself is paged and stored either way).
func (m *Monitor) dispatch(ctx context.Context, opened []Breach, now time.Time) {
	if m.Dispatch == nil {
		return
	}
	for _, b := range opened {
		e := b.Event(now)
		if err := m.Dispatch.Dispatch(ctx, e); err != nil {
			m.Log.Warn("breach dispatch failed", slog.String("fingerprint", e.Fingerprint), slog.Any("error", err))
			continue
		}
		m.Log.Info("breach dispatched", slog.String("fingerprint", e.Fingerprint))
	}
}

func (m *Monitor) deliver(ctx context.Context, d Delivery, now time.Time) error {
	a := d.Alert
	switch d.Action {
	case NotifyOpened:
		ref, err := m.Sink.Opened(ctx, a)
		if err != nil {
			return fmt.Errorf("send opened: %w", err)
		}
		return m.Store.MarkNotified(ctx, a.ID, now, ref)
	case NotifyResolved:
		if err := m.Sink.Resolved(ctx, a); err != nil {
			return fmt.Errorf("send resolved: %w", err)
		}
		return m.Store.MarkResolveNotified(ctx, a.ID, now)
	default:
		if err := m.Sink.Escalate(ctx, a); err != nil {
			return fmt.Errorf("escalate: %w", err)
		}
		m.Log.Warn("alert escalated", slog.Int64("alert_id", a.ID), slog.String("fingerprint", a.Fingerprint))
		return m.Store.MarkEscalated(ctx, a.ID, now)
	}
}

// Run ticks now and then every Settings.Interval until ctx ends. check runs before each tick (the
// caller verifies it still holds the single-instance lock); its error stops Run.
func (m *Monitor) Run(ctx context.Context, check func(context.Context) error) error {
	t := time.NewTicker(m.Settings.Interval)
	defer t.Stop()
	for {
		if err := check(ctx); err != nil {
			if ctx.Err() != nil {
				return nil // shutting down: the check failed because ctx ended
			}
			return err
		}
		if err := m.Tick(ctx); err != nil && ctx.Err() == nil {
			m.Log.Error("monitor tick failed", slog.Any("error", err))
		}
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
	}
}

// LogSink writes alerts to the log instead of Telegram and SMS (MONITOR_SINK=log, dev).
type LogSink struct{ Log *slog.Logger }

func (l LogSink) Opened(_ context.Context, a Alert) (MessageRef, error) {
	l.Log.Warn("ALERT", slog.String("severity", string(a.Severity)), slog.String("rule", a.Rule),
		slog.String("fingerprint", a.Fingerprint), slog.String("summary", a.Summary), slog.String("playbook", Playbook(a.Rule)))
	return MessageRef{}, nil
}

func (l LogSink) Resolved(_ context.Context, a Alert) error {
	l.Log.Info("ALERT RESOLVED", slog.String("severity", string(a.Severity)), slog.String("rule", a.Rule),
		slog.String("fingerprint", a.Fingerprint))
	return nil
}

func (l LogSink) Escalate(_ context.Context, a Alert) error {
	l.Log.Warn("ALERT NOT ACKNOWLEDGED (log sink: no SMS sent)", slog.String("rule", a.Rule), slog.String("fingerprint", a.Fingerprint))
	return nil
}

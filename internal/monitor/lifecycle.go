package monitor

import (
	"fmt"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
)

// Alert is one monitor_alerts row. Zero times mean "not yet".
type Alert struct {
	ID                int64
	Fingerprint       string
	Rule              string
	Severity          Severity
	Summary           string
	OpenedAt          time.Time
	LastSeenAt        time.Time
	NotifiedAt        time.Time
	Message           MessageRef // where the opening message went; zero for the log sink
	AckedAt           time.Time
	AckedBy           string
	EscalatedAt       time.Time
	ResolvedAt        time.Time
	ResolveNotifiedAt time.Time
}

type MessageRef struct{ ChatID, MessageID int64 }

func (a Alert) open() bool { return a.ResolvedAt.IsZero() }

type Touch struct {
	ID      int64
	Summary string
}

type Changes struct {
	Open    []Breach
	Touch   []Touch
	Resolve []int64
	// Stale lists open External alerts last seen before the stale cutoff Sync was given.
	Stale []int64
}

// Sync turns one evaluation into alert changes. External rules are not Evaluate's: their alerts
// are resolved by the reporting service, or here once last seen before staleBefore.
func Sync(r Result, active []Alert, staleBefore time.Time) Changes {
	open := map[string]Alert{}
	for _, a := range active {
		if a.open() {
			open[a.Fingerprint] = a
		}
	}
	var c Changes
	breached := map[string]bool{}
	for _, b := range r.Breaches {
		breached[b.Fingerprint] = true
		if a, ok := open[b.Fingerprint]; ok {
			c.Touch = append(c.Touch, Touch{ID: a.ID, Summary: b.Summary})
		} else {
			c.Open = append(c.Open, b)
		}
	}
	for _, a := range active {
		switch {
		case !a.open():
		case IsExternal(a.Rule):
			if a.LastSeenAt.Before(staleBefore) {
				c.Stale = append(c.Stale, a.ID)
			}
		case !breached[a.Fingerprint] && !r.Skipped[a.Rule]:
			c.Resolve = append(c.Resolve, a.ID)
		}
	}
	return c
}

type Action int

const (
	NotifyOpened Action = iota + 1
	NotifyResolved
	Escalate
)

func (a Action) String() string {
	switch a {
	case NotifyOpened:
		return "notify_opened"
	case NotifyResolved:
		return "notify_resolved"
	case Escalate:
		return "escalate"
	}
	return "unknown"
}

type Delivery struct {
	Action Action
	Alert  Alert
}

// Deliveries lists the messages owed at now. P1 goes out at any time; P2 (opened and resolved
// messages alike) only inside the P2 window, so a P2 raised at night is sent when the window opens
// if it is still open, and a P2 that cleared before it was ever announced sends nothing.
func (s Settings) Deliveries(now time.Time, active []Alert) []Delivery {
	var out []Delivery
	canSend := func(a Alert) bool { return a.Severity == P1 || s.InP2Window(now) }
	for _, a := range active {
		switch {
		case a.open() && a.NotifiedAt.IsZero() && canSend(a):
			out = append(out, Delivery{Action: NotifyOpened, Alert: a})
		case !a.open() && !a.NotifiedAt.IsZero() && a.ResolveNotifiedAt.IsZero() && canSend(a):
			out = append(out, Delivery{Action: NotifyResolved, Alert: a})
		}
		// Escalation counts from opened_at, so it still fires when the Telegram message failed.
		if a.open() && a.Severity == P1 && a.AckedAt.IsZero() && a.EscalatedAt.IsZero() && now.Sub(a.OpenedAt) >= s.AckTimeout {
			out = append(out, Delivery{Action: Escalate, Alert: a})
		}
	}
	return out
}

func laoClock(t time.Time) string { return t.In(earn.Lao).Format("2006-01-02 15:04") + " Lao" }

// OpenedText is the opening message (Telegram): the rule's playbook (T38), then the runbook link
// when runbook is set.
func OpenedText(a Alert, runbook string) string {
	s := fmt.Sprintf("%s alert: %s\n%s\nOpened: %s", a.Severity, a.Rule, a.Summary, laoClock(a.OpenedAt))
	if p := Playbook(a.Rule); p != "" {
		s += "\nPlaybook: " + p
	}
	if runbook != "" {
		s += "\nRunbook: " + runbook
	}
	return s
}

// AckedText replaces the opening message once acknowledged.
func AckedText(a Alert, runbook string) string {
	return OpenedText(a, runbook) + fmt.Sprintf("\n\nAcknowledged by %s at %s", a.AckedBy, laoClock(a.AckedAt))
}

// ResolvedText is the "resolved" message. An External alert resolved after its last report went
// stale says so: the sender may have stopped, not the problem.
func ResolvedText(a Alert) string {
	s := fmt.Sprintf("Resolved: %s alert %s\nOpened %s, resolved %s", a.Severity, a.Rule, laoClock(a.OpenedAt), laoClock(a.ResolvedAt))
	if r, ok := externalRule(a.Rule); ok && a.ResolvedAt.After(a.LastSeenAt) {
		s += fmt.Sprintf("\nNot re-sent since %s: check that %s still reports it.", laoClock(a.LastSeenAt), r.Source)
	}
	return s
}

// SMSText is the escalation SMS; short enough for one or two SMS parts.
func SMSText(a Alert, ackTimeout time.Duration) string {
	return fmt.Sprintf("TripBuddy points %s: %s not acknowledged in %s. Check the on-call Telegram group.", a.Severity, a.Rule, ackTimeout)
}

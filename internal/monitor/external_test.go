package monitor

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

func TestReportValidation(t *testing.T) {
	long := strings.Repeat("x", MaxSummaryLen)
	tests := []struct {
		name string
		r    Report
		code string // "" = accepted
	}{
		{"firing", Report{Rule: RuleDeadLetter, State: ReportFiring, Summary: "3 dead-letter items, oldest 2 h"}, ""},
		{"firing with subject", Report{Rule: RuleDeadLetter, State: ReportFiring, Subject: "7f6c1c1e-4a9b:bucket_1.a", Summary: "s"}, ""},
		{"summary at the limit (runes, not bytes)", Report{Rule: RuleDeadLetter, State: ReportFiring, Summary: strings.Repeat("ລ", MaxSummaryLen)}, ""},
		{"resolved without summary", Report{Rule: RuleDeadLetter, State: ReportResolved}, ""},
		{"no rule", Report{State: ReportFiring, Summary: "s"}, "VALIDATION_ERROR"},
		{"unknown rule", Report{Rule: "disk_full", State: ReportFiring, Summary: "s"}, CodeUnknownAlertRule},
		{"built-in rule is not reportable", Report{Rule: RulePointsSpike, State: ReportResolved}, CodeUnknownAlertRule},
		{"bad state", Report{Rule: RuleDeadLetter, State: "open", Summary: "s"}, "VALIDATION_ERROR"},
		{"firing without summary", Report{Rule: RuleDeadLetter, State: ReportFiring}, "VALIDATION_ERROR"},
		{"summary too long", Report{Rule: RuleDeadLetter, State: ReportFiring, Summary: long + "x"}, "VALIDATION_ERROR"},
		{"summary with control character", Report{Rule: RuleDeadLetter, State: ReportFiring, Summary: "a\nb"}, "VALIDATION_ERROR"},
		{"summary not UTF-8", Report{Rule: RuleDeadLetter, State: ReportFiring, Summary: "a\xffb"}, "VALIDATION_ERROR"},
		{"subject with a space", Report{Rule: RuleDeadLetter, State: ReportFiring, Subject: "a b", Summary: "s"}, "VALIDATION_ERROR"},
		{"subject too long", Report{Rule: RuleDeadLetter, State: ReportFiring, Subject: strings.Repeat("a", MaxSubjectLen+1), Summary: "s"}, "VALIDATION_ERROR"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := newMemStore()
			_, err := Ingest{Store: s, Now: func() time.Time { return monday10 }}.Report(context.Background(), tc.r)
			if tc.code == "" {
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				return
			}
			ae, ok := apperr.As(err)
			if !ok || ae.Kind != apperr.Invalid || ae.Code != tc.code {
				t.Fatalf("err = %v, want %s", err, tc.code)
			}
			if len(s.alerts) != 0 {
				t.Errorf("refused report stored %+v", s.alerts)
			}
		})
	}
}

func TestIngestFireTouchResolve(t *testing.T) {
	s := newMemStore()
	c := &clock{t: monday10}
	in := Ingest{Store: s, Now: c.now}
	report := func(state, summary string) ReportResult {
		t.Helper()
		res, err := in.Report(context.Background(), Report{Rule: RuleDeadLetter, State: state, Subject: "ev-1", Summary: summary})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}

	first := report(ReportFiring, "1 item")
	want := ReportResult{AlertID: 1, Rule: RuleDeadLetter, Fingerprint: "dead_letter:ev-1", Severity: P1, Playbook: "§4.6 dead_letter", Outcome: OutcomeOpened}
	if first != want {
		t.Fatalf("first firing = %+v, want %+v", first, want)
	}
	c.advance(10 * time.Minute)
	if again := report(ReportFiring, "2 items"); again.Outcome != OutcomeUpdated || again.AlertID != 1 {
		t.Fatalf("repeat firing = %+v", again)
	}
	if a := s.alerts; len(a) != 1 || a[0].Summary != "2 items" || !a[0].LastSeenAt.Equal(c.t) || !a[0].OpenedAt.Equal(monday10) {
		t.Fatalf("after repeat: %+v", a)
	}
	if res := report(ReportResolved, ""); res.Outcome != OutcomeResolved || res.AlertID != 1 {
		t.Fatalf("resolved = %+v", res)
	}
	if res := report(ReportResolved, ""); res.Outcome != OutcomeNotOpen || res.AlertID != 0 {
		t.Fatalf("resolved twice = %+v", res)
	}
	if res := report(ReportFiring, "back"); res.Outcome != OutcomeOpened || res.AlertID != 2 {
		t.Fatalf("firing after resolve = %+v", res)
	}
}

// externalRig is a monitor rig with no breaches of its own and an Ingest on the same store.
func externalRig() (*rig, Ingest) {
	r := newRig(monday10)
	r.store.metrics = Metrics{}
	return r, Ingest{Store: r.store, Now: r.clock.now}
}

func fire(t *testing.T, in Ingest, state string) {
	t.Helper()
	if _, err := in.Report(context.Background(), Report{Rule: RuleDeadLetter, State: state, Summary: "2 dead-letter items, oldest 1 h 20 min"}); err != nil {
		t.Fatal(err)
	}
}

// TestExternalAlertLifecycle: Sync leaves a reported alert open while it is re-sent, the P1
// escalates like a built-in one, and it resolves once it goes stale, saying so.
func TestExternalAlertLifecycle(t *testing.T) {
	r, in := externalRig()
	fire(t, in, ReportFiring)
	r.tick(t)
	if len(r.sink.opened) != 1 || r.sink.opened[0].Severity != P1 || r.sink.opened[0].Rule != RuleDeadLetter {
		t.Fatalf("opening message: %+v", r.sink.opened)
	}

	// Re-sent every 10 min for an hour: one alert, never resolved by a tick, one SMS after AckTimeout.
	for range 6 {
		r.clock.advance(5 * time.Minute)
		r.tick(t)
		r.clock.advance(5 * time.Minute)
		fire(t, in, ReportFiring)
		r.tick(t)
	}
	if len(r.store.alerts) != 1 || !r.store.alerts[0].ResolvedAt.IsZero() || len(r.sink.opened) != 1 {
		t.Fatalf("while re-sent: alerts %+v, opened %d", r.store.alerts, len(r.sink.opened))
	}
	if len(r.sink.escalated) != 1 || !r.store.alerts[0].EscalatedAt.Equal(monday10.Add(Default.AckTimeout)) {
		t.Fatalf("escalations %d, escalated_at %v", len(r.sink.escalated), r.store.alerts[0].EscalatedAt)
	}

	// The sender stops: open up to ExternalStaleAfter after the last report, resolved after it.
	lastSeen := r.clock.t
	r.clock.advance(Default.ExternalStaleAfter)
	r.tick(t)
	if !r.store.alerts[0].ResolvedAt.IsZero() {
		t.Fatal("resolved at exactly the stale period")
	}
	r.clock.advance(time.Second)
	r.tick(t)
	a := r.store.alerts[0]
	if !a.ResolvedAt.Equal(r.clock.t) || !a.LastSeenAt.Equal(lastSeen) {
		t.Fatalf("stale alert: %+v", a)
	}
	if len(r.sink.resolved) != 1 || !strings.Contains(ResolvedText(r.sink.resolved[0]), "Not re-sent since") {
		t.Fatalf("resolved messages: %+v", r.sink.resolved)
	}
}

func TestExternalAlertResolvedByReport(t *testing.T) {
	r, in := externalRig()
	fire(t, in, ReportFiring)
	r.tick(t)
	r.clock.advance(5 * time.Minute)
	fire(t, in, ReportResolved)
	r.tick(t)
	r.tick(t)
	if len(r.sink.resolved) != 1 || strings.Contains(ResolvedText(r.sink.resolved[0]), "Not re-sent") {
		t.Fatalf("resolved messages: %+v", r.sink.resolved)
	}
	if len(r.sink.escalated) != 0 {
		t.Errorf("escalated a resolved alert: %+v", r.sink.escalated)
	}
}

// TestExternalRulesAreRules: every External rule has a playbook in Rules (bands_test.go checks
// Rules against ops/bands.yaml) and is not one Evaluate raises itself.
func TestExternalRulesAreRules(t *testing.T) {
	for _, e := range External {
		if Playbook(e.ID) == "" {
			t.Errorf("external rule %s is not in Rules", e.ID)
		}
		if e.Severity != P1 && e.Severity != P2 || e.Source == "" {
			t.Errorf("external rule %+v needs a severity and a source", e)
		}
	}
}

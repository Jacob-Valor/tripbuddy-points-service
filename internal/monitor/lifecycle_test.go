package monitor

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestSync(t *testing.T) {
	staleBefore := monday10.Add(-Default.ExternalStaleAfter)
	active := []Alert{
		{ID: 1, Fingerprint: "points_spike", Rule: RulePointsSpike},                                            // still breached → touch
		{ID: 2, Fingerprint: "wallet_ledger_mismatch", Rule: RuleWalletLedgerMismatch},                         // cleared → resolve
		{ID: 3, Fingerprint: "events_stalled", Rule: RuleEventsStalled},                                        // rule skipped → left open
		{ID: 4, Fingerprint: "cap_streak:u1", Rule: RuleCapStreak, ResolvedAt: monday10, NotifiedAt: monday10}, // resolved earlier
		// External: never a breach of Evaluate, so absence resolves nothing; only a stale report does.
		{ID: 5, Fingerprint: "dead_letter", Rule: RuleDeadLetter, LastSeenAt: staleBefore},                        // seen at the cutoff → left open
		{ID: 6, Fingerprint: "dead_letter:ev-9", Rule: RuleDeadLetter, LastSeenAt: staleBefore.Add(-time.Second)}, // stale → Stale
		{ID: 7, Fingerprint: "dead_letter:ev-8", Rule: RuleDeadLetter, LastSeenAt: staleBefore.Add(-time.Hour), ResolvedAt: monday10, NotifiedAt: monday10},
	}
	r := Result{
		Breaches: []Breach{
			{Fingerprint: "points_spike", Rule: RulePointsSpike, Summary: "new numbers"},
			{Fingerprint: "cap_streak:u1", Rule: RuleCapStreak, Summary: "again"},
		},
		Skipped: map[string]bool{RuleEventsStalled: true},
	}
	got := Sync(r, active, staleBefore)
	want := Changes{
		Open:    []Breach{{Fingerprint: "cap_streak:u1", Rule: RuleCapStreak, Summary: "again"}},
		Touch:   []Touch{{ID: 1, Summary: "new numbers"}},
		Resolve: []int64{2},
		Stale:   []int64{6},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Sync = %+v, want %+v", got, want)
	}
}

func TestDeliveries(t *testing.T) {
	s := Default
	night := lao(2026, 11, 23, 22, 0)
	opened := night.Add(-time.Hour)
	active := []Alert{
		{ID: 1, Severity: P1, OpenedAt: night},                                                     // new P1 → send
		{ID: 2, Severity: P2, OpenedAt: night},                                                     // new P2 at night → held
		{ID: 3, Severity: P1, OpenedAt: opened, NotifiedAt: opened},                                // unacked past timeout → escalate
		{ID: 4, Severity: P1, OpenedAt: opened, NotifiedAt: opened, AckedAt: opened},               // acked → nothing
		{ID: 5, Severity: P1, OpenedAt: opened, NotifiedAt: opened, EscalatedAt: opened},           // escalated once → nothing
		{ID: 6, Severity: P1, OpenedAt: night.Add(-14 * time.Minute), NotifiedAt: night},           // inside timeout → nothing
		{ID: 7, Severity: P1, OpenedAt: opened, NotifiedAt: opened, ResolvedAt: night},             // resolved → resolved message, no SMS
		{ID: 8, Severity: P2, OpenedAt: opened, NotifiedAt: opened, ResolvedAt: night},             // P2 resolved at night → held
		{ID: 9, Severity: P1, OpenedAt: opened, ResolvedAt: night, ResolveNotifiedAt: time.Time{}}, // never announced → nothing
	}
	type d struct {
		id int64
		a  Action
	}
	collect := func(now time.Time) []d {
		var out []d
		for _, x := range s.Deliveries(now, active) {
			out = append(out, d{x.Alert.ID, x.Action})
		}
		return out
	}
	if got, want := collect(night), []d{{1, NotifyOpened}, {3, Escalate}, {7, NotifyResolved}}; !reflect.DeepEqual(got, want) {
		t.Errorf("at night: %v, want %v", got, want)
	}
	// Next morning at 08:00 the held P2 messages go out.
	morning := lao(2026, 11, 24, 8, 0)
	// Alert 1 (P1, never sent) is now 10 h old: it escalates as well.
	if got, want := collect(morning), []d{{1, NotifyOpened}, {1, Escalate}, {2, NotifyOpened}, {3, Escalate}, {6, Escalate}, {7, NotifyResolved}, {8, NotifyResolved}}; !reflect.DeepEqual(got, want) {
		t.Errorf("in the morning: %v, want %v", got, want)
	}
}

func TestTexts(t *testing.T) {
	a := Alert{ID: 7, Rule: RulePointsSpike, Severity: P1, Summary: "1500 points", OpenedAt: monday10,
		AckedBy: "@noy", AckedAt: monday10.Add(5 * time.Minute), ResolvedAt: monday10.Add(time.Hour)}
	for name, tt := range map[string]struct {
		got  string
		want []string
	}{
		"opened":            {OpenedText(a, "https://runbook"), []string{"P1 alert: points_spike", "1500 points", "2026-11-23 10:00 Lao", "\nPlaybook: §4.1 points_spike\nRunbook: https://runbook"}},
		"opened no runbook": {OpenedText(a, ""), []string{"P1 alert", "\nPlaybook: §4.1 points_spike"}},
		"acked":             {AckedText(a, ""), []string{"Playbook: §4.1 points_spike", "Acknowledged by @noy at 2026-11-23 10:05 Lao"}},
		"resolved":          {ResolvedText(a), []string{"Resolved: P1 alert points_spike", "resolved 2026-11-23 11:00 Lao"}},
		"external stale": {ResolvedText(Alert{Rule: RuleDeadLetter, Severity: P1, OpenedAt: monday10, LastSeenAt: monday10.Add(10 * time.Minute),
			ResolvedAt: monday10.Add(40 * time.Minute)}), []string{"Resolved: P1 alert dead_letter", "Not re-sent since 2026-11-23 10:10 Lao: check that tripbuddy-backend still reports it."}},
		"sms": {SMSText(a, 15*time.Minute), []string{"P1: points_spike not acknowledged in 15m0s"}},
	} {
		for _, w := range tt.want {
			if !strings.Contains(tt.got, w) {
				t.Errorf("%s text %q lacks %q", name, tt.got, w)
			}
		}
	}
	if strings.Contains(OpenedText(a, ""), "Runbook") {
		t.Error("runbook line without a runbook URL")
	}
	reported := Alert{Rule: RuleDeadLetter, Severity: P1, OpenedAt: monday10, LastSeenAt: monday10.Add(time.Hour), ResolvedAt: monday10.Add(time.Hour)}
	for _, x := range []Alert{a, reported} {
		if strings.Contains(ResolvedText(x), "Not re-sent") {
			t.Errorf("%s resolved by its source reads as stale: %q", x.Rule, ResolvedText(x))
		}
	}
	if gone := (Alert{Rule: "retired_rule", OpenedAt: monday10}); strings.Contains(OpenedText(gone, ""), "Playbook") {
		t.Error("playbook line for a rule the monitor no longer has")
	}
}

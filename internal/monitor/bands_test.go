package monitor

import (
	"bufio"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestBandsMatchRules: every metric in ops/bands.yaml marked `live_in: cmd/monitor` names exactly
// one `rule:` that the monitor raises and that rule's `playbook:`, and every monitor rule is named
// by one such metric. A plain line scan keeps the test free of a YAML dependency; the file keeps
// one key per line.
func TestBandsMatchRules(t *testing.T) {
	f, err := os.Open("../../ops/bands.yaml")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()

	type metric struct {
		name, liveIn, threshold, playbook string
		rules                             []string
	}
	var metrics []*metric
	value := func(line, key string) (string, bool) {
		v, ok := strings.CutPrefix(line, key+":")
		if !ok {
			return "", false
		}
		v, _, _ = strings.Cut(v, "#")
		return strings.Trim(strings.TrimSpace(v), `"`), true
	}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if name, ok := value(line, "- metric"); ok {
			metrics = append(metrics, &metric{name: name})
			continue
		}
		if len(metrics) == 0 {
			continue
		}
		m := metrics[len(metrics)-1]
		if v, ok := value(line, "live_in"); ok {
			m.liveIn = v
		}
		if v, ok := value(line, "threshold"); ok {
			m.threshold = v
		}
		if v, ok := value(line, "rule"); ok {
			m.rules = append(m.rules, v)
		}
		if v, ok := value(line, "playbook"); ok {
			m.playbook = v
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if len(metrics) == 0 {
		t.Fatal("no metrics found in ops/bands.yaml")
	}

	named := map[string]string{}
	for _, m := range metrics {
		switch {
		case m.liveIn == "cmd/monitor" && len(m.rules) != 1:
			t.Errorf("metric %s is live_in cmd/monitor but names %d rules (want 1 `rule:`)", m.name, len(m.rules))
		case m.liveIn != "cmd/monitor" && (len(m.rules) > 0 || m.playbook != ""):
			t.Errorf("metric %s names rule %v / playbook %q but is not live_in cmd/monitor", m.name, m.rules, m.playbook)
		}
		for _, r := range m.rules {
			if want := bandThresholds(Default)[r]; m.threshold != want {
				t.Errorf("metric %s: threshold %q in ops/bands.yaml, but monitor.Default says %q", m.name, m.threshold, want)
			}
			if !slices.ContainsFunc(Rules, func(x Rule) bool { return x.ID == r }) {
				t.Errorf("metric %s names rule %q, which the monitor does not have (monitor.Rules)", m.name, r)
			}
			if want := Playbook(r); m.playbook != want {
				t.Errorf("metric %s: playbook %q in ops/bands.yaml, but monitor.Rules says %q", m.name, m.playbook, want)
			}
			if prev, dup := named[r]; dup {
				t.Errorf("rule %s is named by both %s and %s", r, prev, m.name)
			}
			named[r] = m.name
		}
	}
	for _, r := range Rules {
		if _, ok := named[r.ID]; !ok {
			t.Errorf("monitor rule %s has no live_in: cmd/monitor metric in ops/bands.yaml", r.ID)
		}
	}
}

// TestRulesListsEveryRule: Rules (what bands.yaml is checked against) covers every rule Evaluate
// raises; its other entries are the External rules.
func TestRulesListsEveryRule(t *testing.T) {
	all := Metrics{
		EarnSpikeWindow: 5000, MismatchedWallets: 1, EarnToday: 5000, LastEventAt: monday10.AddDate(0, 0, -1),
		CappedDays:        map[string][]time.Time{"u": {date(2026, 11, 21), date(2026, 11, 22), date(2026, 11, 23)}},
		AdminEntries:      []AdminEntry{{EntryID: 1, Amount: 5000, CreatedAt: monday10, RequestedBy: "staff", Problem: "no_approval_id"}},
		ReviewQueueOldest: monday10.Add(-40 * time.Hour), ReviewQueuePending: 3,
		VoucherMetrics: VoucherMetrics{VendorSpikeCount: map[string]int64{"v": 50}, VendorToday: map[string]int64{"v": 50},
			UserDays: []VoucherUserDay{{UserID: "u", Day: date(2026, 11, 23), Issued: 9}}},
		ReviewFlaggedOldest: monday10.Add(-50 * time.Hour), ReviewEscalated: 1,
		ReviewSpotCheckOldest: monday10.AddDate(0, 0, -6), ReviewSpotCheckLate: 1,
		PayoutMismatches: []PayoutMismatch{{BatchID: "b-1", Problem: "export_total", Approved: 100, Lines: 100}},
	}
	var raised []string
	for _, b := range Default.Evaluate(monday10, all).Breaches {
		raised = append(raised, b.Rule)
	}
	slices.Sort(raised)
	var want []string
	for _, r := range Rules {
		if !IsExternal(r.ID) {
			want = append(want, r.ID)
		}
	}
	slices.Sort(want)
	if !slices.Equal(raised, want) {
		t.Errorf("Evaluate raised %v, Rules lists %v", raised, want)
	}
}

// TestEveryRuleHasPlaybook: no alert without a playbook (Tech stack §9.3, T38). Every rule names a
// Playbooks section ("§4.n <name>") or a `### <heading>` runbook in ops/monitor.md, and the
// "Playbook per alert" table in ops/monitor.md lists it. A new rule in Rules without one fails here;
// a new rule left out of Rules fails TestRulesListsEveryRule.
func TestEveryRuleHasPlaybook(t *testing.T) {
	raw, err := os.ReadFile("../../ops/monitor.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	section := regexp.MustCompile(`^§\d+\.\d+ \S+$`)
	for _, r := range Rules {
		heading, local := strings.CutPrefix(r.Playbook, "ops/monitor.md ")
		switch {
		case r.Playbook == "":
			t.Errorf("rule %s has no playbook (monitor.Rules)", r.ID)
			continue
		case local && !strings.Contains(doc, "\n### "+heading+"\n"):
			t.Errorf("rule %s: playbook %q, but ops/monitor.md has no `### %s` section", r.ID, r.Playbook, heading)
		case !local && !section.MatchString(r.Playbook):
			t.Errorf("rule %s: playbook %q is neither \"§n.n <name>\" nor \"ops/monitor.md <heading>\"", r.ID, r.Playbook)
		}
		if row := fmt.Sprintf("| `%s` | %s |", r.ID, r.Playbook); !strings.Contains(doc, row) {
			t.Errorf("ops/monitor.md does not list %q", row)
		}
	}
}

// bandThresholds is how ops/bands.yaml words each live rule's threshold for settings s.
func bandThresholds(s Settings) map[string]string {
	return map[string]string{
		RuleWalletLedgerMismatch: "0",
		RulePointsSpike:          fmt.Sprintf("> %dx the same hour over the previous %d days and > %d", s.SpikeFactor, s.SpikeHistoryDays, s.SpikeMinPoints),
		RulePointsDayHigh:        fmt.Sprintf("> %d%% of the previous %d Lao days' daily average and > %d", s.DayHighPercent, s.DayHighHistoryDays, s.DayHighMinPoints),
		RuleCapStreak:            fmt.Sprintf("the %d/day counting cap on %d Lao days in a row", s.DailyCap, s.CapStreakDays),
		RuleEventsStalled: fmt.Sprintf("none for %d h (%02d:00-%02d:00 Lao) after events in the last %d days",
			int(s.StallAfter.Hours()), s.StallFromHour, s.StallToHour, s.StallActivityDays),
		RuleUnapprovedAdminChange: fmt.Sprintf("an admin entry above %d points (either direction) without a second person's approval, read over today and the previous %d Lao days",
			s.ApprovalThreshold, s.AdminLookbackDays),
		RuleAdminAdjustDayHigh: fmt.Sprintf("> %d points (either direction) of one admin's applied adjustments in a Lao day", s.AdminDayHighPoints),
		RuleReviewQueueOld:     fmt.Sprintf("the oldest review queue item (flagged or spot-check) waited more than %d h", int(s.ReviewQueueMaxAge.Hours())),
		RuleVendorSpike: fmt.Sprintf(">= %d redemptions at one vendor in %d min and > %dx its hourly average over the previous %d days",
			s.VendorSpikeMin, int(s.VendorSpikeWindow.Minutes()), s.VendorSpikeFactor, s.VendorSpikeHistoryDays),
		RuleVendorDayHigh: fmt.Sprintf(">= %d redemptions at one vendor so far today and > %dx its daily average over the previous %d Lao days",
			s.VendorDayMin, s.VendorDayFactor, s.VendorDayHistoryDays),
		RuleVoucherUserDayHigh: fmt.Sprintf("> %d vouchers issued to one user in a Lao day, read over today and the previous %d Lao days",
			s.VoucherUserDayMax, s.VoucherLookbackDays),
		RuleReviewEscalated: fmt.Sprintf("a flagged review waited more than %d h since it was queued", int(s.ReviewEscalateAfter.Hours())),
		RuleReviewSpotCheckLate: fmt.Sprintf("a spot-check item undecided more than %d days after the review was written",
			int(s.ReviewSpotCheckLateAfter.Hours()/24)),
		RulePayoutTotalMismatch: "any row: one alert per batch and problem",
		// Detected by tripbuddy-backend (Spec §6 P1, Appendix A "P1 dead-letter age"), not a Settings value.
		RuleDeadLetter: "any item dead-lettered more than 1 h ago",
	}
}

// TestBandsHeaderMatchesTiming: the prose at the top of ops/bands.yaml quotes the tick interval and
// the escalation delay.
func TestBandsHeaderMatchesTiming(t *testing.T) {
	raw, err := os.ReadFile("../../ops/bands.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		fmt.Sprintf("every MONITOR_INTERVAL (%d min)", int(Default.Interval.Minutes())),
		fmt.Sprintf("SMS after %d min unacknowledged", int(Default.AckTimeout.Minutes())),
	} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("ops/bands.yaml does not say %q", want)
		}
	}
}

package monitor

import (
	"bufio"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestBandsMatchRules: every metric in ops/bands.yaml marked `live_in: cmd/monitor` names exactly
// one `rule:` that the monitor raises, and every monitor rule is named by one such metric. A plain
// line scan keeps the test free of a YAML dependency; the file keeps one key per line.
func TestBandsMatchRules(t *testing.T) {
	f, err := os.Open("../../ops/bands.yaml")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()

	type metric struct {
		name, liveIn string
		rules        []string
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
		if v, ok := value(line, "rule"); ok {
			m.rules = append(m.rules, v)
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
		case m.liveIn != "cmd/monitor" && len(m.rules) > 0:
			t.Errorf("metric %s names rule %v but is not live_in cmd/monitor", m.name, m.rules)
		}
		for _, r := range m.rules {
			if !slices.Contains(Rules, r) {
				t.Errorf("metric %s names rule %q, which the monitor does not have (monitor.Rules)", m.name, r)
			}
			if prev, dup := named[r]; dup {
				t.Errorf("rule %s is named by both %s and %s", r, prev, m.name)
			}
			named[r] = m.name
		}
	}
	for _, r := range Rules {
		if _, ok := named[r]; !ok {
			t.Errorf("monitor rule %s has no live_in: cmd/monitor metric in ops/bands.yaml", r)
		}
	}
}

// TestRulesListsEveryRule: Rules (what bands.yaml is checked against) covers every rule Evaluate raises.
func TestRulesListsEveryRule(t *testing.T) {
	all := Metrics{
		EarnSpikeWindow: 5000, MismatchedWallets: 1, EarnToday: 5000, LastEventAt: monday10.AddDate(0, 0, -1),
		CappedDays: map[string][]time.Time{"u": {date(2026, 11, 21), date(2026, 11, 22), date(2026, 11, 23)}},
	}
	var raised []string
	for _, b := range Default.Evaluate(monday10, all).Breaches {
		raised = append(raised, b.Rule)
	}
	slices.Sort(raised)
	want := slices.Clone(Rules)
	slices.Sort(want)
	if !slices.Equal(raised, want) {
		t.Errorf("Evaluate raised %v, Rules lists %v", raised, want)
	}
}

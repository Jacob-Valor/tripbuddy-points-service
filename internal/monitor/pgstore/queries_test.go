package pgstore_test

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// relation matches the table or view after FROM, JOIN, INTO and UPDATE.
var relation = regexp.MustCompile(`(?i)\b(?:from|join|into|update)\s+([a-z_][a-z0-9_.]*)`)

// TestQueriesUseViewsOnly: the monitor reads the ledger only through the reporting views (migration
// 00006) and writes only its own monitor_* tables, so a ledger schema change cannot silently break it.
func TestQueriesUseViewsOnly(t *testing.T) {
	src, err := os.ReadFile("../../../db/queries/monitor.sql")
	if err != nil {
		t.Fatal(err)
	}
	var sqlOnly strings.Builder
	for line := range strings.SplitSeq(string(src), "\n") {
		if code, _, _ := strings.Cut(line, "--"); strings.TrimSpace(code) != "" {
			sqlOnly.WriteString(code + "\n")
		}
	}
	matches := relation.FindAllStringSubmatch(sqlOnly.String(), -1)
	if len(matches) < 10 {
		t.Fatalf("only %d relations found; is the pattern still right?", len(matches))
	}
	for _, m := range matches {
		name := strings.ToLower(m[1])
		switch {
		case name == "set": // ON CONFLICT ... DO UPDATE SET
		case strings.HasPrefix(name, "v_"), strings.HasPrefix(name, "monitor_"), strings.HasPrefix(name, "pg_catalog."):
		default:
			t.Errorf("db/queries/monitor.sql uses %q; read the ledger through a v_* view (migration 00006 or later)", name)
		}
	}
}

func TestRelationPattern(t *testing.T) {
	for q, want := range map[string]string{
		"SELECT x FROM point_entries WHERE": "point_entries",
		"select 1 from v_earn_entries":      "v_earn_entries",
		"LEFT JOIN wallets w ON":            "wallets",
		"INSERT INTO monitor_alerts (id)":   "monitor_alerts",
		"UPDATE monitor_state SET":          "monitor_state",
		"FROM pg_catalog.pg_locks WHERE":    "pg_catalog.pg_locks",
	} {
		m := relation.FindStringSubmatch(q)
		if m == nil || m[1] != want {
			t.Errorf("%q → %v, want %q", q, m, want)
		}
	}
}

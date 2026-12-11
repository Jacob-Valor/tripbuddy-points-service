package pgutil_test

import (
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
)

const dsn = "postgres://u@localhost/db"

func params(t *testing.T, p pgutil.Profile) (map[string]string, int32) {
	t.Helper()
	cfg, err := p.Config(dsn)
	if err != nil {
		t.Fatal(err)
	}
	return cfg.ConnConfig.RuntimeParams, cfg.MaxConns
}

func timeout(t *testing.T, rp map[string]string, key string) time.Duration {
	t.Helper()
	d, err := time.ParseDuration(rp[key])
	if err != nil {
		t.Fatalf("%s = %q: %v", key, rp[key], err)
	}
	return d
}

func TestAPIProfile(t *testing.T) {
	rp, conns := params(t, pgutil.API(7))
	if conns != 7 || timeout(t, rp, "statement_timeout") != pgutil.APIStatementTimeout ||
		timeout(t, rp, "lock_timeout") != 5*time.Second || timeout(t, rp, "idle_in_transaction_session_timeout") != 15*time.Second {
		t.Errorf("conns %d, params %v", conns, rp)
	}
}

// The feed horizon relies on a whole API transaction ending in time, not just each statement.
func TestAPIProfileBoundsTransaction(t *testing.T) {
	rp, _ := params(t, pgutil.API(1))
	if got := timeout(t, rp, "transaction_timeout"); got != pgutil.APIStatementTimeout {
		t.Errorf("transaction_timeout = %s, want %s", got, pgutil.APIStatementTimeout)
	}
	if rp, _ := params(t, pgutil.Report); rp["transaction_timeout"] != "" {
		t.Errorf("report profile got transaction_timeout %q; its scans run for minutes", rp["transaction_timeout"])
	}
}

// D.9 scans the whole ledger: the API's 10 s statement_timeout would kill the job on a real ledger.
func TestReportProfileAllowsLongQueries(t *testing.T) {
	rp, _ := params(t, pgutil.Report)
	if limit := timeout(t, rp, "statement_timeout"); limit < 5*time.Minute {
		t.Errorf("statement_timeout = %s, want at least 5m", limit)
	}
}

// Every profile bounds lock waits and statements: a program without limits hangs on a stuck row.
func TestEveryProfileIsBounded(t *testing.T) {
	for name, p := range map[string]pgutil.Profile{"api": pgutil.API(1), "report": pgutil.Report, "monitor": pgutil.Monitor, "reconcile": pgutil.Reconcile, "retention": pgutil.Retention, "expire": pgutil.Expire, "expire-vouchers": pgutil.ExpireVouchers, "deletion": pgutil.Deletion, "import-wallets": pgutil.ImportWallets, "return-migrated-cash": pgutil.ReturnMigratedCash, "payables": pgutil.Payables} {
		rp, conns := params(t, p)
		if conns < 1 || timeout(t, rp, "statement_timeout") == 0 || timeout(t, rp, "lock_timeout") == 0 {
			t.Errorf("%s: conns %d, params %v", name, conns, rp)
		}
	}
	if rp, _ := params(t, pgutil.Monitor); rp["application_name"] != "points-monitor" {
		t.Errorf("monitor application_name = %q", rp["application_name"])
	}
}

func TestOpenRejectsBadURL(t *testing.T) {
	if _, err := pgutil.Open(t.Context(), "postgres://%%", pgutil.Monitor); err == nil {
		t.Error("bad URL accepted")
	}
}

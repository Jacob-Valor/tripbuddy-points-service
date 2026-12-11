package internal_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"strings"
	"testing"
)

const module = "github.com/paperplanehq/tripbuddy-points-service"

type pkg struct {
	ImportPath string
	Imports    []string // direct, non-test
	Deps       []string // transitive, non-test
}

func listPackages(t *testing.T) map[string]pkg {
	t.Helper()
	out, err := exec.Command("go", "list", "-deps", "-json", module+"/...").Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			t.Fatalf("go list: %v\n%s", err, ee.Stderr)
		}
		t.Fatalf("go list: %v", err)
	}
	pkgs := map[string]pkg{}
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var p pkg
		if err := dec.Decode(&p); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			t.Fatalf("decode go list output: %v", err)
		}
		if p.ImportPath == module || strings.HasPrefix(p.ImportPath, module+"/") {
			pkgs[p.ImportPath] = p
		}
	}
	if len(pkgs) < 10 {
		t.Fatalf("only %d module packages listed", len(pkgs))
	}
	return pkgs
}

func under(path, rel string) bool {
	full := module + "/" + rel
	return path == full || strings.HasPrefix(path, full+"/")
}

func isPgx(path string) bool {
	return path == "github.com/jackc/pgx/v5" || strings.HasPrefix(path, "github.com/jackc/pgx/v5/")
}

// Modules (areas) and their Postgres adapters. Generated sqlc packages sit inside the adapter that
// owns them. A module's routes are its handler subpackage; internal/server only mounts them.
var (
	domains = []string{"internal/earn", "internal/ledger", "internal/killswitch", "internal/monitor", "internal/adjust", "internal/audit",
		"internal/report", "internal/issue", "internal/creator", "internal/creatorcash", "internal/review", "internal/payable", "internal/payout"}
	adapters = []string{"internal/ledger/pgrepo", "internal/killswitch/pgrepo", "internal/monitor/pgrepo", "internal/platform/pgutil",
		"internal/adjust/pgrepo", "internal/audit/pgrepo", "internal/report/pgrepo", "internal/monitor/notify",
		"internal/auth/pgnonces", "internal/issue/pgrepo", "internal/creator/pgrepo", "internal/creatorcash/pgrepo", "internal/review/pgrepo", "internal/payable/pgrepo", "internal/payout/pgrepo"}
)

func isAdapter(path string) bool {
	for _, a := range adapters {
		if under(path, a) {
			return true
		}
	}
	return false
}

// forbidden is the table of import edges that must not exist, checked transitively (Deps): the
// importer tree must not reach the imported tree by any path. unless names one importer tree the
// row does not apply to (an agreed departure, ARCHITECTURE.md).
var forbidden = []struct {
	from, to string
	why      string
	unless   string
}{
	// The public API records alerts other services report (POST /internal/v1/alerts); only
	// cmd/monitor delivers them.
	{"internal/server/public", "internal/monitor/notify", "the public API does not run the monitor's delivery", ""},
	{"internal/server/public", "internal/adjust", "the public API does no staff work (cmd/admin does)", ""},
	{"internal/server/public", "internal/report", "reports are staff-only (cmd/admin)", ""},
	{"internal/server/public", "internal/issue", "the issue log is staff-only (cmd/admin)", ""},
	{"internal/server/public", "internal/server/staff", "the public API and the staff API are separate processes", ""},
	{"internal/server/staff", "internal/server/public", "the public API and the staff API are separate processes", ""},
	// Modules are siblings: none reaches another except through the edges the code needs (adjust →
	// ledger/audit/earn, killswitch → audit/earn, ledger → earn, report → earn, issue → ledger/audit,
	// review → ledger/audit/earn).
	// The rest are denied in both directions.
	{"internal/issue", "internal/killswitch", "the issue log is its own area", ""},
	{"internal/issue", "internal/monitor", "the issue log is its own area", ""},
	{"internal/issue", "internal/adjust", "the issue log is its own area", ""},
	{"internal/issue", "internal/report", "the issue log is its own area", ""},
	{"internal/issue", "internal/server", "modules do not mount routes", ""},
	{"internal/earn", "internal/issue", "earn rules are pure", ""},
	{"internal/ledger", "internal/issue", "the issue log sits above the ledger", ""},
	{"internal/killswitch", "internal/issue", "kill switches are their own area", ""},
	{"internal/monitor", "internal/issue", "the monitor is its own area", ""},
	{"internal/audit", "internal/issue", "the audit log records, it knows no area", ""},
	{"internal/adjust", "internal/issue", "adjustments are their own area", ""},
	{"internal/report", "internal/issue", "the report is its own area", ""},
	{"internal/platform", "internal/issue", "platform code knows no module", ""},
	{"internal/auth", "internal/issue", "token code knows no module", ""},
	{"internal/clients", "internal/issue", "a client wraps one outside system", ""},
	{"internal/dashboard", "internal/issue", "the dashboard server only serves files", ""},
	// The review queue (intent 0050) sits above the ledger: review → ledger, audit, earn.
	{"internal/server/public", "internal/review", "the review queue is staff-only (cmd/admin)", ""},
	{"internal/review", "internal/killswitch", "the review queue reads switches through the ledger", ""},
	{"internal/review", "internal/monitor", "the review queue is its own area", ""},
	{"internal/review", "internal/adjust", "the review queue is its own area", ""},
	{"internal/review", "internal/report", "the review queue is its own area", ""},
	{"internal/review", "internal/issue", "the review queue is its own area", ""},
	{"internal/review", "internal/server", "modules do not mount routes", ""},
	{"internal/earn", "internal/review", "earn rules are pure", ""},
	{"internal/ledger", "internal/review", "the review queue sits above the ledger", ""},
	{"internal/killswitch", "internal/review", "kill switches are their own area", ""},
	{"internal/monitor", "internal/review", "the monitor reads v_review_queue, not the module", ""},
	{"internal/audit", "internal/review", "the audit log records, it knows no area", ""},
	{"internal/adjust", "internal/review", "adjustments are their own area", ""},
	{"internal/issue", "internal/review", "the issue log is its own area", ""},
	{"internal/report", "internal/review", "the report is its own area", ""},
	{"internal/platform", "internal/review", "platform code knows no module", ""},
	{"internal/auth", "internal/review", "token code knows no module", ""},
	{"internal/clients", "internal/review", "a client wraps one outside system", ""},
	{"internal/dashboard", "internal/review", "the dashboard server only serves files", ""},
	// The vendor payable (intent 0026) uses audit and earn (Lao months) only; its LAK never meets
	// the points code, and no module reaches it (the report reads its tables with its own query).
	{"internal/server/public", "internal/payable", "the vendor payable is staff-only (cmd/admin)", ""},
	{"internal/payable", "internal/ledger", "vendor LAK never touches points", ""},
	{"internal/payable", "internal/issue", "the vendor payable is its own area", ""},
	{"internal/payable", "internal/adjust", "the vendor payable is its own area", ""},
	{"internal/payable", "internal/killswitch", "the vendor payable is its own area", ""},
	{"internal/payable", "internal/monitor", "the vendor payable is its own area", ""},
	{"internal/payable", "internal/report", "the vendor payable is its own area", ""},
	{"internal/payable", "internal/server", "modules do not mount routes", ""},
	{"internal/earn", "internal/payable", "earn rules are pure", ""},
	{"internal/ledger", "internal/payable", "points never depend on vendor LAK", ""},
	{"internal/issue", "internal/payable", "the issue log is its own area", ""},
	{"internal/adjust", "internal/payable", "adjustments are their own area", ""},
	{"internal/killswitch", "internal/payable", "kill switches are their own area", ""},
	{"internal/monitor", "internal/payable", "the monitor is its own area", ""},
	{"internal/audit", "internal/payable", "the audit log records, it knows no area", ""},
	{"internal/report", "internal/payable", "the report reads vendor tables through its own query", ""},
	{"internal/platform", "internal/payable", "platform code knows no module", ""},
	{"internal/auth", "internal/payable", "token code knows no module", ""},
	{"internal/clients", "internal/payable", "a client wraps one outside system", ""},
	{"internal/dashboard", "internal/payable", "the dashboard server only serves files", ""},
	{"internal/earn", "internal/ledger", "earn rules are below the ledger", ""},
	{"internal/earn", "internal/killswitch", "earn rules are pure", ""},
	{"internal/earn", "internal/monitor", "earn rules are pure", ""},
	{"internal/earn", "internal/audit", "earn rules are pure", ""},
	{"internal/earn", "internal/adjust", "earn rules are pure", ""},
	{"internal/earn", "internal/report", "earn rules are pure", ""},
	{"internal/ledger", "internal/killswitch", "the ledger reads switches through its Switches port", ""},
	{"internal/ledger", "internal/monitor", "the monitor watches the ledger, not the other way round", ""},
	{"internal/ledger", "internal/adjust", "adjustments sit above the ledger", ""},
	{"internal/ledger", "internal/audit", "the ledger knows no staff audit", ""},
	{"internal/ledger", "internal/report", "the ledger knows no report", ""},
	{"internal/killswitch", "internal/ledger", "kill switches are their own area", ""},
	{"internal/killswitch", "internal/monitor", "kill switches are their own area", ""},
	{"internal/killswitch", "internal/adjust", "kill switches are their own area", ""},
	{"internal/killswitch", "internal/report", "kill switches are their own area", ""},
	{"internal/monitor", "internal/ledger", "the monitor reads the ledger's views, not its code", ""},
	{"internal/monitor", "internal/killswitch", "the monitor is its own area", ""},
	{"internal/monitor", "internal/adjust", "the monitor is its own area", ""},
	{"internal/monitor", "internal/audit", "the monitor is its own area", ""},
	{"internal/monitor", "internal/report", "the monitor is its own area", ""},
	{"internal/audit", "internal/ledger", "the audit log records, it knows no area", ""},
	{"internal/audit", "internal/adjust", "the audit log records, it knows no area", ""},
	{"internal/audit", "internal/killswitch", "the audit log records, it knows no area", ""},
	{"internal/audit", "internal/report", "the audit log records, it knows no area", ""},
	{"internal/audit", "internal/monitor", "the audit log records, it knows no area", ""},
	{"internal/audit", "internal/earn", "the audit log records, it knows no area", ""},
	{"internal/report", "internal/ledger", "the report reads the ledger tables through its own queries", ""},
	{"internal/report", "internal/adjust", "the report is its own area", ""},
	{"internal/report", "internal/killswitch", "the report is its own area", ""},
	{"internal/report", "internal/monitor", "the report is its own area", ""},
	{"internal/report", "internal/audit", "the report is its own area", ""},
	{"internal/adjust", "internal/monitor", "adjustments are their own area", ""},
	{"internal/adjust", "internal/killswitch", "adjustments are their own area", ""},
	{"internal/adjust", "internal/report", "adjustments are their own area", ""},
	// Creator eligibility (intent 0041) imports no module; creator events reach it through the
	// ledger's CreatorEvents port, wired in cmd/api. Later intents add their edges here (0042-0046).
	{"internal/creator", "internal/earn", "creator eligibility is pure and imports no module", ""},
	{"internal/creator", "internal/ledger", "creator eligibility is pure and imports no module", ""},
	{"internal/creator", "internal/killswitch", "creator eligibility is pure and imports no module", ""},
	{"internal/creator", "internal/monitor", "creator eligibility is pure and imports no module", ""},
	{"internal/creator", "internal/adjust", "creator eligibility is pure and imports no module", ""},
	{"internal/creator", "internal/audit", "creator eligibility is pure and imports no module", ""},
	{"internal/creator", "internal/report", "creator eligibility is pure and imports no module", ""},
	{"internal/creator", "internal/issue", "creator eligibility is pure and imports no module", ""},
	{"internal/creator", "internal/server", "creator eligibility is pure and imports no module", ""},
	{"internal/earn", "internal/creator", "earn rules are pure", ""},
	{"internal/ledger", "internal/creator", "creator events reach the creator module through the ledger's port", ""},
	{"internal/killswitch", "internal/creator", "kill switches are their own area", ""},
	{"internal/monitor", "internal/creator", "the monitor is its own area", ""},
	{"internal/audit", "internal/creator", "the audit log records, it knows no area", ""},
	{"internal/report", "internal/creator", "the report is its own area", ""},
	{"internal/issue", "internal/creator", "the issue log is its own area", ""},
	{"internal/platform", "internal/creator", "platform code knows no module", ""},
	{"internal/auth", "internal/creator", "token code knows no module", ""},
	{"internal/clients", "internal/creator", "a client wraps one outside system", ""},
	{"internal/dashboard", "internal/creator", "the dashboard server only serves files", ""},
	{"internal/server/public", "internal/creator", "the public API reaches creators only through the ledger port", ""},
	// Creator cash (intent 0042) may import creator, earn and audit; its event reaches it through the
	// ledger's CreatorCashEvents port, wired in cmd/api. adjust → creatorcash and adjust → creator are intent 0045's edges.
	{"internal/creatorcash", "internal/ledger", "creator cash reaches the ledger only through its event port", ""},
	{"internal/creatorcash", "internal/killswitch", "the ledger reads creator.earn before the transaction", ""},
	{"internal/creatorcash", "internal/monitor", "creator cash is its own area", ""},
	{"internal/creatorcash", "internal/adjust", "creator cash is its own area", ""},
	{"internal/creatorcash", "internal/report", "creator cash is its own area", ""},
	{"internal/creatorcash", "internal/issue", "creator cash is its own area", ""},
	{"internal/creatorcash", "internal/server", "modules do not mount routes", ""},
	{"internal/creator", "internal/creatorcash", "creator eligibility is pure and imports no module", ""},
	{"internal/earn", "internal/creatorcash", "earn rules are pure", ""},
	{"internal/ledger", "internal/creatorcash", "creator.views_qualified reaches creator cash through the ledger's port", ""},
	{"internal/killswitch", "internal/creatorcash", "kill switches are their own area", ""},
	{"internal/monitor", "internal/creatorcash", "the monitor is its own area", ""},
	{"internal/audit", "internal/creatorcash", "the audit log records, it knows no area", ""},
	{"internal/report", "internal/creatorcash", "the report is its own area", ""},
	{"internal/issue", "internal/creatorcash", "the issue log is its own area", ""},
	{"internal/platform", "internal/creatorcash", "platform code knows no module", ""},
	{"internal/auth", "internal/creatorcash", "token code knows no module", ""},
	{"internal/clients", "internal/creatorcash", "a client wraps one outside system", ""},
	{"internal/dashboard", "internal/creatorcash", "the dashboard server only serves files", ""},
	// Creator payout (intent 0043) may import creator (the migrated cash deadline) and audit; it
	// reaches creator_earnings and the creators lock through its adapter, and the ban port (part c)
	// through a factory cmd/api wires, so no module imports it.
	{"internal/payout", "internal/earn", "creator payout is its own area", ""},
	{"internal/payout", "internal/ledger", "creator payout is its own area", ""},
	{"internal/payout", "internal/killswitch", "creator payout is its own area", ""},
	{"internal/payout", "internal/monitor", "creator payout is its own area", ""},
	{"internal/payout", "internal/adjust", "creator payout is its own area", ""},
	{"internal/payout", "internal/report", "creator payout is its own area", ""},
	{"internal/payout", "internal/issue", "creator payout is its own area", ""},
	{"internal/payout", "internal/review", "creator payout is its own area", ""},
	{"internal/payout", "internal/payable", "creator payout is its own area", ""},
	{"internal/payout", "internal/creatorcash", "creator payout is its own area", ""},
	{"internal/payout", "internal/server", "modules do not mount routes", ""},
	{"internal/earn", "internal/payout", "earn rules are pure", ""},
	{"internal/ledger", "internal/payout", "the ban port reaches payout through a factory cmd/api wires", ""},
	{"internal/killswitch", "internal/payout", "kill switches are their own area", ""},
	{"internal/monitor", "internal/payout", "the monitor reads v_payout_batch_mismatch, not the module", ""},
	{"internal/audit", "internal/payout", "the audit log records, it knows no area", ""},
	{"internal/report", "internal/payout", "the report is its own area", ""},
	{"internal/issue", "internal/payout", "the issue log is its own area", ""},
	{"internal/creator", "internal/payout", "creator eligibility is pure and imports no module", ""},
	{"internal/creatorcash", "internal/payout", "creator cash is its own area", ""},
	{"internal/adjust", "internal/payout", "adjustments are their own area", ""},
	{"internal/payable", "internal/payout", "the vendor payable is its own area", ""},
	{"internal/review", "internal/payout", "the review queue is its own area", ""},
	{"internal/platform", "internal/payout", "platform code knows no module", ""},
	{"internal/auth", "internal/payout", "token code knows no module", ""},
	{"internal/clients", "internal/payout", "a client wraps one outside system", ""},
	{"internal/dashboard", "internal/payout", "the dashboard server only serves files", ""},
	{"internal/server/public", "internal/payout", "creator payout is staff-only (cmd/admin)", ""},
	// A module never mounts its own routes: internal/server does.
	{"internal/earn", "internal/server", "modules do not mount routes", ""},
	{"internal/ledger", "internal/server", "modules do not mount routes", ""},
	{"internal/killswitch", "internal/server", "modules do not mount routes", ""},
	{"internal/monitor", "internal/server", "modules do not mount routes", ""},
	{"internal/adjust", "internal/server", "modules do not mount routes", ""},
	{"internal/audit", "internal/server", "modules do not mount routes", ""},
	{"internal/report", "internal/server", "modules do not mount routes", ""},
	// Shared layers (platform, auth, clients) know no module. platform/config reads the environment and
	// checks values with monitor.Default, auth.KeySetMaxAge and two client validators: a listed departure.
	{"internal/platform", "internal/earn", "platform code knows no module", "internal/platform/config"}, // through monitor.Default
	{"internal/platform", "internal/ledger", "platform code knows no module", ""},
	{"internal/platform", "internal/killswitch", "platform code knows no module", ""},
	{"internal/platform", "internal/monitor", "platform code knows no module", "internal/platform/config"},
	{"internal/platform", "internal/adjust", "platform code knows no module", ""},
	{"internal/platform", "internal/audit", "platform code knows no module", ""},
	{"internal/platform", "internal/report", "platform code knows no module", ""},
	{"internal/platform", "internal/server", "platform code knows no module", ""},
	{"internal/platform", "internal/dashboard", "platform code knows no module", ""},
	{"internal/platform", "internal/auth", "platform is below auth", "internal/platform/config"},
	{"internal/platform", "internal/clients", "platform is below the clients", "internal/platform/config"},
	{"internal/auth", "internal/earn", "token code knows no module", ""},
	{"internal/auth", "internal/ledger", "token code knows no module", ""},
	{"internal/auth", "internal/killswitch", "token code knows no module", ""},
	{"internal/auth", "internal/monitor", "token code knows no module", ""},
	{"internal/auth", "internal/adjust", "token code knows no module", ""},
	{"internal/auth", "internal/audit", "token code knows no module", ""},
	{"internal/auth", "internal/report", "token code knows no module", ""},
	{"internal/auth", "internal/server", "token code knows no module", ""},
	{"internal/auth", "internal/clients", "token code calls no outside system", ""},
	{"internal/auth", "internal/platform/config", "config is read in cmd/* and passed in", ""},
	{"internal/clients", "internal/earn", "a client wraps one outside system", ""},
	{"internal/clients", "internal/ledger", "a client wraps one outside system", ""},
	{"internal/clients", "internal/killswitch", "a client wraps one outside system", ""},
	{"internal/clients", "internal/monitor", "a client wraps one outside system", ""},
	{"internal/clients", "internal/adjust", "a client wraps one outside system", ""},
	{"internal/clients", "internal/audit", "a client wraps one outside system", ""},
	{"internal/clients", "internal/report", "a client wraps one outside system", ""},
	{"internal/clients", "internal/server", "a client wraps one outside system", ""},
	{"internal/clients", "internal/auth", "a client wraps one outside system", ""},
	{"internal/clients", "internal/platform/config", "config is read in cmd/* and passed in", ""},
	{"internal/platform/config", "internal/ledger", "config only reads the environment", ""},
	{"internal/platform/config", "internal/killswitch", "config only reads the environment", ""},
	{"internal/platform/config", "internal/adjust", "config only reads the environment", ""},
	{"internal/platform/config", "internal/report", "config only reads the environment", ""},
	{"internal/dashboard", "internal/ledger", "the dashboard server only serves files", ""},
	{"internal/dashboard", "internal/adjust", "the dashboard server only serves files", ""},
	{"internal/dashboard", "internal/killswitch", "the dashboard server only serves files", ""},
	{"internal/dashboard", "internal/report", "the dashboard server only serves files", ""},
	{"internal/dashboard", "internal/server", "the dashboard server only serves files", ""},
}

// TestOnlyDashboardEmbedsWeb: the built app (package web) goes into cmd/dashboard only, so the
// money binaries never carry the front end, and cmd/dashboard never reaches pgx.
func TestOnlyDashboardEmbedsWeb(t *testing.T) {
	for name, p := range listPackages(t) {
		for _, dep := range p.Deps {
			if dep == module+"/web" && name != module+"/cmd/dashboard" {
				t.Errorf("%s depends on web", name)
			}
			if name == module+"/cmd/dashboard" && isPgx(dep) {
				t.Errorf("cmd/dashboard depends on %s", dep)
			}
		}
	}
}

func TestForbiddenEdges(t *testing.T) {
	pkgs := listPackages(t)
	for _, e := range forbidden {
		found := false
		for name, p := range pkgs {
			if !under(name, e.from) || (e.unless != "" && under(name, e.unless)) {
				continue
			}
			found = true
			for _, dep := range p.Deps {
				if under(dep, e.to) && !under(dep, e.from) {
					t.Errorf("%s depends on %s: %s", name, dep, e.why)
				}
			}
		}
		if !found {
			t.Errorf("no package under %s: update the forbidden-edge table", e.from)
		}
	}
}

// TestDomainStaysPure: the domain packages hold the rules and must not reach HTTP or SQL, even
// transitively (adapters and test helpers: TestOnlyCmdWiresAdapters, TestNoTestHelpersInBinaries).
func TestDomainStaysPure(t *testing.T) {
	pkgs := listPackages(t)
	for _, d := range domains {
		name := module + "/" + d
		p, ok := pkgs[name]
		if !ok {
			t.Fatalf("package %s not found", name)
		}
		for _, dep := range p.Deps {
			if dep == "net/http" || dep == "database/sql" || isPgx(dep) {
				t.Errorf("%s depends on %s", name, dep)
			}
		}
	}
}

// TestOnlyCmdWiresAdapters: storage adapters are imported only by cmd/* (composition) and by other
// adapter code (an adapter's own sqlc package, pgutil); pgx stays inside adapters and cmd/*.
func TestOnlyCmdWiresAdapters(t *testing.T) {
	for name, p := range listPackages(t) {
		if under(name, "cmd") {
			continue
		}
		for _, imp := range p.Imports {
			switch {
			case isAdapter(imp) && !isAdapter(name):
				t.Errorf("%s imports adapter %s; only cmd/* wires adapters", name, imp)
			case isPgx(imp) && !isAdapter(name):
				t.Errorf("%s imports %s; pgx stays in the adapters", name, imp)
			case strings.HasSuffix(imp, "db") && isAdapter(imp) && !strings.HasPrefix(imp, name+"/"):
				t.Errorf("%s imports %s; a sqlc package belongs to its parent adapter only", name, imp)
			}
		}
	}
}

// TestNoTestHelpersInBinaries: testpg (and testcontainers) never reach non-test code.
func TestNoTestHelpersInBinaries(t *testing.T) {
	for name, p := range listPackages(t) {
		if under(name, "internal/platform/testpg") {
			continue
		}
		for _, dep := range p.Deps {
			if under(dep, "internal/platform/testpg") || strings.HasPrefix(dep, "github.com/testcontainers/") {
				t.Errorf("%s depends on %s", name, dep)
			}
		}
	}
}

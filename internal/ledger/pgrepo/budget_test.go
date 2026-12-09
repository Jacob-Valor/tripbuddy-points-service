package pgrepo_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/testpg"
)

const content = "budget:content" // the budget a post earn (category create) draws

// setBudget sets every slice of the content budget (the package's tests share it).
func setBudget(t *testing.T, perSlice int) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `UPDATE account_slices SET balance = $2 WHERE account_id = $1`, content, perSlice); err != nil {
		t.Fatal(err)
	}
}

func slice(t *testing.T, s int) int {
	t.Helper()
	return countRows(t, `SELECT balance FROM account_slices WHERE account_id = $1 AND slice = $2`, content, s)
}

type drawRow struct {
	slice  *int
	amount int
}

func draws(t *testing.T, entryID int64) []drawRow {
	t.Helper()
	rows, err := pool.Query(context.Background(), `SELECT slice, amount FROM budget_draws WHERE entry_id = $1`, entryID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []drawRow
	for rows.Next() {
		var r drawRow
		if err := rows.Scan(&r.slice, &r.amount); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

// appService is the ledger as points_app, the API's role, so the draw also proves its grants.
func appService(t *testing.T) *ledger.Service {
	t.Helper()
	applyRoles(t)
	cfg, err := pgutil.API(4).Config(testpg.WithUser(adminDSN, "points_app", "points_app"))
	if err != nil {
		t.Fatal(err)
	}
	app, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	return ledger.NewService(pgrepo.New(app), switches(app), earn.Default, func() time.Time { return t0 })
}

// TestEarnDrawsOneBudgetSliceOnPostgres: with the switch on, a post earn takes its points from one
// slice of budget:content in its own transaction; a retried event draws nothing again.
func TestEarnDrawsOneBudgetSliceOnPostgres(t *testing.T) {
	requireDB(t)
	shadowOn(t)
	setBudget(t, 100)
	svc := appService(t)
	u := user(t)
	res := send(t, svc, u, post{eventID: "e1", postID: "p1", at: t0})
	if res.Amount <= 0 || res.EntryID == nil {
		t.Fatalf("earn: %+v", res)
	}
	home := ledger.HomeSlice(u)
	d := draws(t, *res.EntryID)
	if len(d) != 1 || d[0].slice == nil || *d[0].slice != home || d[0].amount != res.Amount {
		t.Fatalf("draws = %+v, want slice %d amount %d", d, home, res.Amount)
	}
	if got := slice(t, home); got != 100-res.Amount {
		t.Errorf("slice %d = %d, want %d", home, got, 100-res.Amount)
	}
	if again := send(t, svc, u, post{eventID: "e1", postID: "p1", at: t0}); !again.Duplicate {
		t.Fatalf("retry: %+v", again)
	}
	if got := countRows(t, `SELECT sum(balance)::int FROM account_slices WHERE account_id = $1`, content); got != 1600-res.Amount {
		t.Errorf("budget = %d after a retry, want %d", got, 1600-res.Amount)
	}
}

// TestEmptyBudgetIsAGapOnPostgres: no slice holds the earn (hard stop): A pays it as before, the
// budget is untouched and the gap is recorded; reconcile logs it without a mismatch.
func TestEmptyBudgetIsAGapOnPostgres(t *testing.T) {
	requireDB(t)
	shadowOn(t)
	setBudget(t, 1)
	svc := appService(t)
	u := user(t)
	res := send(t, svc, u, post{eventID: "e1", postID: "p1", at: t0})
	if res.Amount <= 1 || res.EntryID == nil || wallet(t, svc, u).Balance != res.Amount {
		t.Fatalf("A's earn changed: %+v", res)
	}
	if got := funderRows(t, u); len(got) != 1 || got[0].balance != res.Amount {
		t.Fatalf("funder accounts: %+v", got)
	}
	if d := draws(t, *res.EntryID); len(d) != 1 || d[0].slice != nil || d[0].amount != res.Amount {
		t.Fatalf("gap = %+v", d)
	}
	if got := countRows(t, `SELECT sum(balance)::int FROM account_slices WHERE account_id = $1`, content); got != 16 {
		t.Errorf("budget = %d, want 16 untouched", got)
	}
	sum, err := ledger.ReconcileAccounts(context.Background(), pgrepo.New(pool), t0.Add(-1))
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, g := range sum.Gaps {
		found = found || g.EntryID == *res.EntryID
	}
	if !found {
		t.Errorf("gap not reported: %+v", sum.Gaps)
	}
}

func TestShadowOffDrawsNothingOnPostgres(t *testing.T) {
	requireDB(t)
	setBudget(t, 100)
	u := user(t)
	res := send(t, service(t0), u, post{eventID: "e1", postID: "p1", at: t0}) // switch seeded off
	if res.EntryID == nil || len(draws(t, *res.EntryID)) != 0 || slice(t, ledger.HomeSlice(u)) != 100 {
		t.Fatalf("switch off drew a budget: %+v", res)
	}
}

// TestSlicesAndDrawsHoldTheMoneyRules: no slice goes below 0 and a draw is never changed or removed.
func TestSlicesAndDrawsHoldTheMoneyRules(t *testing.T) {
	requireDB(t)
	ctx := context.Background()
	setBudget(t, 5)
	var pe *pgconn.PgError
	_, err := pool.Exec(ctx, `UPDATE account_slices SET balance = balance - 6 WHERE account_id = $1 AND slice = 0`, content)
	if !errors.As(err, &pe) || pe.Code != "23514" {
		t.Fatalf("slice below 0: %v", err)
	}
	for _, q := range []string{`UPDATE budget_draws SET amount = amount + 1`, `DELETE FROM budget_draws`, `TRUNCATE budget_draws`} {
		if _, err := pool.Exec(ctx, q); !errors.As(err, &pe) || pe.Code != "23001" {
			t.Errorf("%s: %v", q, err)
		}
	}
}

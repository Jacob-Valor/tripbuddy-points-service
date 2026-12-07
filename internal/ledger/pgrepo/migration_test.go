package pgrepo_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/testpg"
)

var migratedAt = time.Date(2026, 12, 9, 18, 30, 0, 0, time.UTC) // 01:30 on 10 Dec in Vientiane

func plan(t *testing.T, w ledger.OldWallet) ledger.WalletMigration {
	t.Helper()
	m, err := ledger.PlanMigration(w)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func scratchPool(t *testing.T, name string) *pgxpool.Pool {
	t.Helper()
	ctx := context.Background()
	dsn := testpg.ScratchDB(t, name)
	if err := migrateUp(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	p, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

// TestWalletMigrationApply: entry, wallet, creator row and record land together; the checks pass
// from the database; re-runs are no-ops; other values are refused; the spike view skips migration.
func TestWalletMigrationApply(t *testing.T) {
	requireDB(t)
	ctx := context.Background()
	p := scratchPool(t, "wallet_migration")
	repo := pgrepo.New(p)
	mig := ledger.NewMigrator(repo, func() time.Time { return migratedAt })
	file := []ledger.WalletMigration{
		plan(t, ledger.OldWallet{UserID: "alice", OldBalance: 100, CreatorPoints: 30, CreatorLAK: 2500}),
		plan(t, ledger.OldWallet{UserID: "bob", OldBalance: 20, CreatorPoints: 50, CreatorLAK: 5000}),
		plan(t, ledger.OldWallet{UserID: "carol", CreatorPoints: 10, CreatorLAK: 900}),
	}
	for _, w := range file {
		if ok, err := mig.Apply(ctx, w); !ok || err != nil {
			t.Fatalf("%s: apply = %v, %v", w.UserID, ok, err)
		}
	}

	var typ, category, day, funded, reason, source, sourceID string
	var amount int
	var created time.Time
	var unlocked bool
	if err := p.QueryRow(ctx, `SELECT type, category, amount, action_day::text, funded_by, reason, source_type, source_id,
		spendable_after IS NULL, created_at FROM point_entries WHERE rule_key = 'migration:alice:earn:alice:1'`).
		Scan(&typ, &category, &amount, &day, &funded, &reason, &source, &sourceID, &unlocked, &created); err != nil {
		t.Fatal(err)
	}
	if typ != "earn" || category != "admin" || amount != 700 || day != "2026-12-10" || funded != "tripbuddy" ||
		reason != ledger.ReasonMigration || source != "migration" || sourceID != "alice" || !unlocked || !created.Equal(migratedAt) {
		t.Errorf("entry: %s %s %d %s %s %s %s %s unlocked=%v %s", typ, category, amount, day, funded, reason, source, sourceID, unlocked, created)
	}
	var balance int
	var activity time.Time
	if err := p.QueryRow(ctx, `SELECT balance, last_activity_at FROM wallets WHERE user_id = 'alice'`).Scan(&balance, &activity); err != nil {
		t.Fatal(err)
	}
	if balance != 700 || !activity.Equal(migratedAt) {
		t.Errorf("alice wallet: %d %s", balance, activity)
	}
	var wallets, entries int
	if err := p.QueryRow(ctx, `SELECT (SELECT count(*) FROM wallets), (SELECT count(*) FROM point_entries)`).Scan(&wallets, &entries); err != nil {
		t.Fatal(err)
	}
	if wallets != 1 || entries != 1 {
		t.Errorf("bob and carol carry no points: %d wallets, %d entries", wallets, entries)
	}
	rows, err := p.Query(ctx, `SELECT c.user_id, c.amount_lak, c.idempotency_key, c.created_by, m.creator_earning_id = c.id
		FROM creator_earnings c JOIN wallet_migrations m USING (user_id) ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for rows.Next() {
		var user, key, by string
		var lak int64
		var linked bool
		if err := rows.Scan(&user, &lak, &key, &by, &linked); err != nil {
			t.Fatal(err)
		}
		got = append(got, strings.Join([]string{user, key, by}, " "))
		if !linked || (user == "alice" && lak != 2500) || (user == "bob" && lak != 2000) {
			t.Errorf("creator row %s: %d linked=%v", user, lak, linked)
		}
	}
	if rows.Err() != nil || strings.Join(got, "|") != "alice migration:alice migration|bob migration:bob migration" {
		t.Errorf("creator rows %v %v (carol's shortfall uses up her cash: none)", got, rows.Err())
	}

	c, err := mig.Check(ctx, file)
	if err != nil || !c.OK() || c.Done != 3 || len(c.Pending) != 0 {
		t.Fatalf("check after writing: %+v %v", c, err)
	}
	if sum, err := ledger.Reconcile(ctx, repo); err != nil || !sum.OK() {
		t.Errorf("wallet cache vs ledger: %+v %v", sum, err)
	}

	// Re-run: already applied. Changed values: refused, nothing written.
	for _, w := range file {
		if ok, err := mig.Apply(ctx, w); ok || err != nil {
			t.Errorf("%s re-run = %v, %v", w.UserID, ok, err)
		}
	}
	changed := plan(t, ledger.OldWallet{UserID: "alice", OldBalance: 101, CreatorPoints: 30, CreatorLAK: 2500})
	if _, err := mig.Apply(ctx, changed); !errors.Is(err, ledger.ErrMigrationMismatch) {
		t.Errorf("changed values: %v", err)
	}
	if err := p.QueryRow(ctx, `SELECT balance FROM wallets WHERE user_id = 'alice'`).Scan(&balance); err != nil || balance != 700 {
		t.Errorf("after re-runs alice has %d (%v)", balance, err)
	}

	// The spike rules read v_earn_entries: a post earn shows, the migration entry does not.
	svc := ledger.NewService(repo, switches(p), earn.Default, func() time.Time { return migratedAt })
	ev, raw := postEvent("alice", post{"e1", "p1", migratedAt, 0})
	if _, err := svc.HandleEvent(ctx, ev, raw); err != nil {
		t.Fatal(err)
	}
	var viewRows, viewSum int
	if err := p.QueryRow(ctx, `SELECT count(*), COALESCE(sum(amount), 0) FROM v_earn_entries`).Scan(&viewRows, &viewSum); err != nil {
		t.Fatal(err)
	}
	if viewRows != 1 || viewSum == 700 {
		t.Errorf("v_earn_entries: %d rows, %d points; want only the post", viewRows, viewSum)
	}

	// A stray migration creator row fails check (b) from the database.
	if _, err := p.Exec(ctx, `INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, reason, created_by, created_at)
		VALUES ('bob', 'migration', 1, 'migration:bob:2', 'stray row for the test', 'test', now())`); err != nil {
		t.Fatal(err)
	}
	if c, err := mig.Check(ctx, file); err != nil || c.OK() || len(c.Failures) != 1 || c.Failures[0].UserID != "bob" ||
		!strings.HasPrefix(c.Failures[0].Problem, "stored: (b)") {
		t.Errorf("check with a stray row: %+v %v", c, err)
	}
}

// A failure late in a user's transaction (wallet update overflows) leaves nothing of that user.
func TestWalletMigrationFailureRollsBackUser(t *testing.T) {
	requireDB(t)
	ctx := context.Background()
	u := user(t)
	if _, err := pool.Exec(ctx, `INSERT INTO wallets (user_id, balance) VALUES ($1, 2147483000)`, u); err != nil {
		t.Fatal(err)
	}
	w := plan(t, ledger.OldWallet{UserID: u, OldBalance: 100, CreatorPoints: 30, CreatorLAK: 2500})
	if ok, err := ledger.NewMigrator(pgrepo.New(pool), nil).Apply(ctx, w); ok || err == nil {
		t.Fatalf("apply = %v, %v; want the wallet update to fail", ok, err)
	}
	var entries, creators, records, balance int
	if err := pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM point_entries WHERE user_id = $1),
		(SELECT count(*) FROM creator_earnings WHERE user_id = $1),
		(SELECT count(*) FROM wallet_migrations WHERE user_id = $1),
		(SELECT balance FROM wallets WHERE user_id = $1)`, u).Scan(&entries, &creators, &records, &balance); err != nil {
		t.Fatal(err)
	}
	if entries+creators+records != 0 || balance != 2147483000 {
		t.Errorf("left behind: %d entries, %d creator rows, %d records, balance %d", entries, creators, records, balance)
	}
}

// Money rule 3: concurrent runs for the same users pay once; the others report already applied.
func TestWalletMigrationConcurrentRuns(t *testing.T) {
	requireDB(t)
	ctx := context.Background()
	points := plan(t, ledger.OldWallet{UserID: user(t), OldBalance: 100, CreatorPoints: 30, CreatorLAK: 2500})
	cashOnly := plan(t, ledger.OldWallet{UserID: user(t), OldBalance: 30, CreatorPoints: 30, CreatorLAK: 2500})
	mig := ledger.NewMigrator(pgrepo.New(pool), nil)
	for _, w := range []ledger.WalletMigration{points, cashOnly} {
		var wg sync.WaitGroup
		var mu sync.Mutex
		applied := 0
		for range 8 {
			wg.Go(func() {
				ok, err := mig.Apply(ctx, w)
				if err != nil {
					t.Error(err)
				}
				mu.Lock()
				defer mu.Unlock()
				if ok {
					applied++
				}
			})
		}
		wg.Wait()
		var entries, sum, creators, records int
		if err := pool.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM point_entries WHERE user_id = $1),
			(SELECT COALESCE(sum(balance), 0) FROM wallets WHERE user_id = $1),
			(SELECT count(*) FROM creator_earnings WHERE user_id = $1),
			(SELECT count(*) FROM wallet_migrations WHERE user_id = $1)`, w.UserID).Scan(&entries, &sum, &creators, &records); err != nil {
			t.Fatal(err)
		}
		wantEntries := 0
		if w.NewPoints > 0 {
			wantEntries = 1
		}
		if applied != 1 || entries != wantEntries || sum != int(w.NewPoints) || creators != 1 || records != 1 {
			t.Errorf("%s: applied %d, entries %d, balance %d, creator rows %d, records %d", w.UserID, applied, entries, sum, creators, records)
		}
	}
}

// Money rule 3: an entry already holding the migration rule_key, without a record, is refused and
// nothing of the user is written.
func TestWalletMigrationRuleKeyTaken(t *testing.T) {
	requireDB(t)
	ctx := context.Background()
	u := user(t)
	if _, err := pool.Exec(ctx, `INSERT INTO point_entries (user_id, type, category, amount, rule_key, action_day, reason, source_type, source_id)
		VALUES ($1, 'earn', 'admin', 5, $2, '2026-12-10', 'other', 'migration', $1)`, u, ledger.MigrationRuleKey(u)); err != nil {
		t.Fatal(err)
	}
	w := plan(t, ledger.OldWallet{UserID: u, OldBalance: 100, CreatorPoints: 30, CreatorLAK: 2500})
	ok, err := ledger.NewMigrator(pgrepo.New(pool), nil).Apply(ctx, w)
	if ok || err == nil || !strings.Contains(err.Error(), "already exists without a migration record") {
		t.Fatalf("apply = %v, %v", ok, err)
	}
	var entries, creators, records, balance int
	if err := pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM point_entries WHERE user_id = $1),
		(SELECT count(*) FROM creator_earnings WHERE user_id = $1),
		(SELECT count(*) FROM wallet_migrations WHERE user_id = $1),
		(SELECT COALESCE(sum(balance), 0) FROM wallets WHERE user_id = $1)`, u).Scan(&entries, &creators, &records, &balance); err != nil {
		t.Fatal(err)
	}
	if entries != 1 || creators+records+balance != 0 {
		t.Errorf("refused apply wrote: %d entries, %d creator rows, %d records, balance %d", entries, creators, records, balance)
	}
}

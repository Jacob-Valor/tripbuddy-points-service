package pgrepo_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib" // "pgx" database/sql driver for goose

	"github.com/paperplanehq/tripbuddy-points-service/db"
	"github.com/paperplanehq/tripbuddy-points-service/internal/killswitch"
	"github.com/paperplanehq/tripbuddy-points-service/internal/killswitch/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
	"github.com/paperplanehq/tripbuddy-points-service/internal/testpg"
)

var (
	pool     *pgxpool.Pool
	ownerDSN string
)

func TestMain(m *testing.M) {
	os.Exit(testpg.Main(m, func(dsn string) error {
		ownerDSN = dsn
		ctx := context.Background()
		conn, err := sql.Open("pgx", dsn)
		if err != nil {
			return err
		}
		defer func() { _ = conn.Close() }()
		mig, err := db.NewMigrator(conn)
		if err != nil {
			return err
		}
		if _, err := mig.Up(ctx); err != nil {
			return err
		}
		if err := db.ApplyRoles(ctx, conn); err != nil {
			return err
		}
		if _, err := conn.ExecContext(ctx, `ALTER ROLE points_app PASSWORD 'points_app'`); err != nil {
			return err
		}
		pool, err = pgxpool.New(ctx, dsn)
		return err
	}))
}

func pgCode(err error) string {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.Code
	}
	return ""
}

func uniqueKey(prefix string) string { return prefix + strconv.FormatInt(time.Now().UnixNano(), 36) }

func countChanges(t *testing.T, key string) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM kill_switch_changes WHERE key = $1`, key).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSaveListOff(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	repo := pgrepo.New(pool)
	key := uniqueKey("redeem.vendor.v")
	at := time.Date(2026, 11, 23, 4, 0, 0, 123000, time.UTC)

	saved, err := repo.Save(ctx, killswitch.Switch{Key: key, Off: true, Reason: "abuse wave", ChangedBy: "admin-1", ChangedAt: at})
	if err != nil || saved.Key != key || !saved.Off || saved.ChangedBy != "admin-1" || !saved.ChangedAt.Equal(at) {
		t.Fatalf("save = %+v %v", saved, err)
	}
	if off, err := repo.Off(ctx, []string{key, "payout.all"}); err != nil || !slices.Equal(off, []string{key}) {
		t.Errorf("off = %v %v", off, err)
	}
	if _, err := repo.Save(ctx, killswitch.Switch{Key: key, Off: false, Reason: "wave over", ChangedBy: "admin-2", ChangedAt: at.Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if off, err := repo.Off(ctx, []string{key}); err != nil || len(off) != 0 {
		t.Errorf("off after on = %v %v", off, err)
	}
	list, err := repo.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(list, func(s killswitch.Switch) bool { return s.Key == key })
	if i < 0 || list[i].Off || list[i].Reason != "wave over" || list[i].ChangedBy != "admin-2" {
		t.Errorf("listed = %+v", list)
	}
	if n := countChanges(t, key); n != 2 {
		t.Errorf("audit rows = %d, want 2", n)
	}
	// A save the database rejects writes neither the row nor the audit row.
	if _, err := repo.Save(ctx, killswitch.Switch{Key: "earn.everything", Off: true, Reason: "valid reason", ChangedBy: "a", ChangedAt: at}); pgCode(err) != "23514" {
		t.Errorf("bad key: err = %v, want check_violation", err)
	}
	if n := countChanges(t, "earn.everything"); n != 0 {
		t.Errorf("rejected save wrote %d audit rows", n)
	}
}

func TestBusySave(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	key := uniqueKey("game.sponsor.b")
	repo := pgrepo.New(pool)
	if _, err := repo.Save(ctx, killswitch.Switch{Key: key, Off: true, Reason: "busy test", ChangedBy: "a", ChangedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	cfg, err := pgutil.PoolConfig(ownerDSN, 2)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["lock_timeout"] = "200ms"
	fast, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer fast.Close()
	holder, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(ctx) }()
	if _, err := holder.Exec(ctx, `SELECT 1 FROM kill_switches WHERE key = $1 FOR UPDATE`, key); err != nil {
		t.Fatal(err)
	}
	_, err = pgrepo.New(fast).Save(ctx, killswitch.Switch{Key: key, Off: false, Reason: "busy test", ChangedBy: "a", ChangedAt: time.Now()})
	if !errors.Is(err, killswitch.ErrBusy) {
		t.Fatalf("err = %v, want killswitch.ErrBusy", err)
	}
}

// TestAuditAppendOnly: kill_switch_changes cannot be rewritten, by the owner (trigger) or by the
// runtime role (no privilege); points_app can still change switches.
func TestAuditAppendOnly(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	key := uniqueKey("game.sponsor.s")
	if _, err := pgrepo.New(pool).Save(ctx, killswitch.Switch{Key: key, Off: true, Reason: "audit test", ChangedBy: "admin-1", ChangedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	stmts := []string{
		`UPDATE kill_switch_changes SET actor_id = 'someone-else' WHERE key = $1`,
		`DELETE FROM kill_switch_changes WHERE key = $1`,
	}
	for _, stmt := range stmts {
		if _, err := pool.Exec(ctx, stmt, key); pgCode(err) != "23001" {
			t.Errorf("owner %s: err = %v, want restrict_violation", stmt, err)
		}
	}
	if _, err := pool.Exec(ctx, `TRUNCATE kill_switch_changes`); pgCode(err) != "23001" {
		t.Errorf("owner TRUNCATE: err = %v, want restrict_violation", err)
	}

	app, err := pgxpool.New(ctx, testpg.WithUser(ownerDSN, "points_app", "points_app"))
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	for _, stmt := range stmts {
		if _, err := app.Exec(ctx, stmt, key); pgCode(err) != "42501" {
			t.Errorf("points_app %s: err = %v, want insufficient_privilege", stmt, err)
		}
	}
	if _, err := app.Exec(ctx, `DELETE FROM kill_switches WHERE key = $1`, key); pgCode(err) != "42501" {
		t.Errorf("points_app DELETE kill_switches: err = %v, want insufficient_privilege", err)
	}
	if _, err := pgrepo.New(app).Save(ctx, killswitch.Switch{Key: key, Off: false, Reason: "audit test", ChangedBy: "admin-1", ChangedAt: time.Now()}); err != nil {
		t.Errorf("Save as points_app: %v", err)
	}
	if n := countChanges(t, key); n != 2 {
		t.Errorf("audit rows = %d, want 2", n)
	}

	// The database rejects keys and reasons the service would reject.
	for _, bad := range []struct{ key, reason string }{{"earn.everything", "valid reason"}, {"payout.all", "abc"}} {
		_, err := pool.Exec(ctx, `INSERT INTO kill_switches (key, off, reason, changed_by) VALUES ($1, true, $2, 'a')`, bad.key, bad.reason)
		if pgCode(err) != "23514" {
			t.Errorf("insert %+v: err = %v, want check_violation", bad, err)
		}
	}
}

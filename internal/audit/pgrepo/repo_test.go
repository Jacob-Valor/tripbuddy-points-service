package pgrepo_test

import (
	"context"
	"database/sql"
	"math"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib" // "pgx" database/sql driver for goose

	"github.com/paperplanehq/tripbuddy-points-service/db"
	"github.com/paperplanehq/tripbuddy-points-service/internal/audit"
	"github.com/paperplanehq/tripbuddy-points-service/internal/audit/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/testpg"
)

func TestMain(m *testing.M) {
	os.Exit(testpg.Main(m, func(dsn string) error {
		conn, err := sql.Open("pgx", dsn)
		if err != nil {
			return err
		}
		defer func() { _ = conn.Close() }()
		mig, err := db.NewMigrator(conn)
		if err != nil {
			return err
		}
		_, err = mig.Up(context.Background())
		return err
	}))
}

// An entry the audit_log would reject, or whose before/after cannot be stored as JSON, fails the
// write and leaves no row: an approval must never commit with a missing or empty audit trail.
func TestAuditRefusesWithoutWriting(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, testpg.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	at := time.Date(2026, 11, 24, 3, 0, 0, 123456789, time.UTC)
	valid := audit.Entry{Actor: "staff-a", Action: "adjustment.approved", SubjectType: "adjustment", SubjectID: "adj-1",
		Reason: "event prize", Before: map[string]string{"status": "pending"}, After: map[string]string{"status": "approved"}, At: at}
	noActor, badBefore, badAfter := valid, valid, valid
	noActor.Actor = ""
	badBefore.Before = math.NaN()
	badAfter.After = map[string]any{"ch": make(chan int)}

	for name, e := range map[string]audit.Entry{"no actor": noActor, "bad before": badBefore, "bad after": badAfter} {
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := pgrepo.NewWriter(tx).Audit(ctx, e); err == nil {
			t.Errorf("%s: written without error", name)
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM audit_log`).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s: %d rows (%v)", name, n, err)
		}
		_ = tx.Rollback(ctx)
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := pgrepo.NewWriter(tx).Audit(ctx, valid); err != nil {
		t.Fatal(err)
	}
	var after string
	var created time.Time
	if err := tx.QueryRow(ctx, `SELECT after::text, created_at FROM audit_log WHERE subject_id = 'adj-1'`).Scan(&after, &created); err != nil {
		t.Fatal(err)
	}
	if after != `{"status": "approved"}` || !created.Equal(at.Truncate(time.Microsecond)) {
		t.Errorf("row after = %s, created_at = %v", after, created)
	}
}

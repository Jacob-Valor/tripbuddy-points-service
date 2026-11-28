package pgnonces_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib" // "pgx" database/sql driver for goose

	"github.com/paperplanehq/tripbuddy-points-service/db"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/authn/pgnonces"
	"github.com/paperplanehq/tripbuddy-points-service/internal/testpg"
)

func TestMain(m *testing.M) {
	os.Exit(testpg.Main(m, func(dsn string) error {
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
		_, err = conn.ExecContext(ctx, `ALTER ROLE points_app PASSWORD 'points_app'`)
		return err
	}))
}

// TestNoncesAsRuntimeRole runs as points_app (db/roles.sql): a nonce is single-use per caller,
// expired nonces are deleted, and a used nonce cannot be rewritten.
func TestNoncesAsRuntimeRole(t *testing.T) {
	ctx := context.Background()
	app, err := pgxpool.New(ctx, testpg.WithUser(testpg.DSN(t), "points_app", "points_app"))
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	s := pgnonces.New(app)
	now := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)

	use := func(caller, nonce string, expires time.Time, want bool) {
		t.Helper()
		if fresh, err := s.Use(ctx, caller, nonce, expires); err != nil || fresh != want {
			t.Fatalf("Use(%s, %s) = %t, %v; want %t", caller, nonce, fresh, err, want)
		}
	}
	use("events", "n1", now.Add(-time.Second), true)
	use("events", "n1", now.Add(time.Hour), false)
	use("admin", "n1", now.Add(time.Hour), true)
	use("events", "n2", now, true)
	use("events", "n3", now.Add(time.Second), true)

	if n, err := s.DeleteExpired(ctx, now); err != nil || n != 2 {
		t.Fatalf("DeleteExpired = %d, %v; want 2 (n1 and n2 of events)", n, err)
	}
	use("events", "n3", now.Add(time.Hour), false)
	use("events", "n1", now.Add(time.Hour), true)

	_, err = app.Exec(ctx, `UPDATE request_nonces SET expires_at = now()`)
	var pe *pgconn.PgError
	if !errors.As(err, &pe) || pe.Code != "42501" {
		t.Errorf("points_app UPDATE request_nonces: err = %v, want insufficient_privilege", err)
	}
}

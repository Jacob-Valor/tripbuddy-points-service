package main

import (
	"context"
	"database/sql"
	"log/slog"
	"os"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib" // "pgx" database/sql driver for goose

	"github.com/paperplanehq/tripbuddy-points-service/db"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/testpg"
)

func TestMain(m *testing.M) { os.Exit(testpg.Main(m, nil)) }

var quiet = slog.New(slog.DiscardHandler)

func TestUsageErrors(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://app@localhost:1/points")
	if err := run(context.Background(), quiet, []string{"now"}, time.Now); err == nil {
		t.Error("arguments: want usage error")
	}
	t.Setenv("INBOUND_PAYLOAD_RETENTION", "0s")
	if err := run(context.Background(), quiet, nil, time.Now); err == nil {
		t.Error("INBOUND_PAYLOAD_RETENTION=0s: want error")
	}
	t.Setenv("INBOUND_PAYLOAD_RETENTION", "")
	t.Setenv("DATABASE_URL", "")
	if err := run(context.Background(), quiet, nil, time.Now); err == nil {
		t.Error("no DATABASE_URL: want error")
	}
	t.Setenv("DATABASE_URL", "postgres://app@127.0.0.1:1/points?connect_timeout=1")
	if err := run(context.Background(), quiet, nil, time.Now); err == nil {
		t.Error("unreachable database: want error")
	}
}

// TestRetention runs as points_app (UPDATE on inbound_events, DELETE on request_nonces): payloads
// older than the retention are nulled, newer ones kept, expired nonces deleted, live ones kept, and
// a second run changes nothing.
func TestRetention(t *testing.T) {
	ownerURL := testpg.ScratchDB(t, "retention_cmd")
	ctx := context.Background()
	conn, err := sql.Open("pgx", ownerURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	m, err := db.NewMigrator(conn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Up(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.ApplyRoles(ctx, conn); err != nil {
		t.Fatal(err)
	}
	exec := func(q string) {
		t.Helper()
		if _, err := conn.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`ALTER ROLE points_app PASSWORD 'points_app'`)
	exec(`INSERT INTO inbound_events (event_id, type, payload, payload_sha256, result, received_at) VALUES
	      ('old', 'post.created', '{}', '\x01', '{}', '2026-08-01T00:00:00Z'),
	      ('new', 'post.created', '{}', '\x02', '{}', '2026-11-01T00:00:00Z')`)
	exec(`INSERT INTO request_nonces (caller, nonce, expires_at) VALUES
	      ('events', 'expired', '2026-11-25T23:59:59Z'), ('admin', 'live', '2026-11-26T00:10:00Z')`)
	t.Setenv("DATABASE_URL", testpg.WithUser(ownerURL, "points_app", "points_app"))
	t.Setenv("INBOUND_PAYLOAD_RETENTION", "")
	now := func() time.Time { return time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC) } // cutoff 2026-08-28

	pruned := func() []string {
		t.Helper()
		rows, err := conn.QueryContext(ctx, `SELECT event_id FROM inbound_events WHERE payload IS NULL AND payload_sha256 IS NOT NULL ORDER BY event_id`)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = rows.Close() }()
		var ids []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				t.Fatal(err)
			}
			ids = append(ids, id)
		}
		return ids
	}
	for range 2 {
		if err := run(ctx, quiet, nil, now); err != nil {
			t.Fatal(err)
		}
		if got := pruned(); len(got) != 1 || got[0] != "old" {
			t.Fatalf("pruned = %v, want [old]", got)
		}
		var left string
		if err := conn.QueryRowContext(ctx, `SELECT string_agg(caller || ':' || nonce, ',') FROM request_nonces`).Scan(&left); err != nil {
			t.Fatal(err)
		}
		if left != "admin:live" {
			t.Fatalf("nonces left = %q, want admin:live", left)
		}
	}
}

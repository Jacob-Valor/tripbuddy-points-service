package db_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/paperplanehq/tripbuddy-points-service/db"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/testpg"
)

// Every migration that re-adds kill_switches_key_check must keep the keys earlier ones seeded:
// 00051 (redeem.issue) runs after 00030 (creator.earn, creator.guarantee, seeded off), and a CHECK
// without the creator keys fails on those rows or, once added, refuses turning them back on.
func TestVoucherIssueSwitchKeepsCreatorKeys(t *testing.T) {
	ctx := context.Background()
	conn, err := sql.Open("pgx", testpg.ScratchDB(t, "switch_key_check"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	m, err := db.NewMigrator(conn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.UpTo(ctx, 51); err != nil {
		t.Fatalf("migrate up to 00051: %v", err)
	}
	for _, key := range []string{"creator.earn", "creator.guarantee", "redeem.issue"} {
		if _, err := conn.ExecContext(ctx, `UPDATE kill_switches SET off = NOT off WHERE key = $1`, key); err != nil {
			t.Errorf("%s after 00051: %v", key, err)
		}
		var ok bool
		if err := conn.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM kill_switches WHERE key = $1)`, key).Scan(&ok); err != nil || !ok {
			t.Errorf("%s is not seeded after 00051 (err %v)", key, err)
		}
	}
}

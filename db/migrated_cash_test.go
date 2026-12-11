package db_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
)

// Migration 00067: a migrated_cash_returns record must name the user's own to_points row and
// migrated_cash entry, return min(migration, balance) LAK as points rounded up, carry the deadline
// of its launch day, and never change; points_app may only append it.
func TestMigratedCashReturnRules(t *testing.T) {
	ctx := context.Background()
	id := func(tx pgx.Tx, q string, args ...any) (int64, error) {
		var v int64
		err := tx.QueryRow(ctx, q+" RETURNING id", args...).Scan(&v)
		return v, err
	}
	// write gives u1 a migration row of migration LAK and a correction of extra LAK (0: none), then
	// returns returned LAK and points with the entry's rule_key, and records it from the launch day.
	write := func(tx pgx.Tx, migration, extra, returned, points int64, ruleKey, launch, deadline string) error {
		if _, err := id(tx, `INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, reason, created_by, created_at)
			VALUES ('u1', 'migration', $1, 'migration:u1', 'old creator points', 'migration', now())`, migration); err != nil {
			return err
		}
		if extra != 0 {
			if _, err := id(tx, `INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, approval_id, reason, created_by, created_at)
				VALUES ('u1', 'adjustment', $1, 'adjustment:x1', 'r1', 'staff correction', 's1', now())`, extra); err != nil {
				return err
			}
		}
		cash, err := id(tx, `INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, reason, created_by, created_at)
			VALUES ('u1', 'to_points', $1, 'to_points:u1', 'returned as points', 'system', now())`, -returned)
		if err != nil {
			return err
		}
		entry, err := id(tx, `INSERT INTO point_entries (user_id, type, category, amount, rule_key, action_day, funded_by, reason,
			source_type, source_id) VALUES ('u1', 'earn', 'admin', $1, $2, '2027-06-24', 'tripbuddy', 'migrated_cash_points', 'migrated_cash', 'u1')`,
			points, ruleKey)
		if err != nil {
			return err
		}
		return exec(tx, `INSERT INTO migrated_cash_returns (user_id, migration_lak, returned_lak, points, launch_day, deadline,
			creator_earning_id, entry_id, returned_at) VALUES ('u1', $1, $2, $3, $4, $5, $6, $7, '2027-06-24T03:00:00Z')`,
			migration, returned, points, launch, deadline, cash, entry)
	}
	const (
		key      = "migrated_cash:u1:earn:u1:1"
		launch   = "2026-12-17"
		deadline = "2027-06-16T17:00:00Z" // 2027-06-17 00:00 Lao
	)
	full := func(tx pgx.Tx) error { return write(tx, 12_345, 0, 12_345, 1_235, key, launch, deadline) }
	cases := []struct {
		name string
		want string
		run  func(tx pgx.Tx) error
	}{
		{"a whole return rounded up", "", full},
		{"a return lowered to the balance", "", func(tx pgx.Tx) error {
			return write(tx, 50_000, -20_000, 30_000, 3_000, key, launch, deadline)
		}},
		{"a deadline clamped to the month end", "", func(tx pgx.Tx) error {
			return write(tx, 100, 0, 100, 10, key, "2026-08-31", "2027-02-27T17:00:00Z")
		}},
		{"points rounded down", checkViolation, func(tx pgx.Tx) error {
			return write(tx, 12_345, 0, 12_345, 1_234, key, launch, deadline)
		}},
		{"more than the balance", checkViolation, func(tx pgx.Tx) error {
			return write(tx, 50_000, -20_000, 50_000, 5_000, key, launch, deadline)
		}},
		{"less than min(migration, balance)", checkViolation, func(tx pgx.Tx) error {
			return write(tx, 50_000, 0, 30_000, 3_000, key, launch, deadline)
		}},
		{"an entry that is not the return entry", checkViolation, func(tx pgx.Tx) error {
			return write(tx, 100, 0, 100, 10, "migration:u1:earn:u1:1", launch, deadline)
		}},
		{"a deadline that is not launch day + 6 months", checkViolation, func(tx pgx.Tx) error {
			return write(tx, 100, 0, 100, 10, key, launch, "2027-06-17T00:00:00Z")
		}},
		{"returned before the deadline", checkViolation, func(tx pgx.Tx) error {
			return write(tx, 100, 0, 100, 10, key, "2027-01-01", "2027-06-30T17:00:00Z")
		}},
		{"a stored record is changed", restrictViolation, func(tx pgx.Tx) error {
			if err := full(tx); err != nil {
				return err
			}
			return exec(tx, `UPDATE migrated_cash_returns SET returned_at = now() WHERE user_id = 'u1'`)
		}},
		{"a stored record is deleted", restrictViolation, func(tx pgx.Tx) error {
			if err := full(tx); err != nil {
				return err
			}
			return exec(tx, `DELETE FROM migrated_cash_returns WHERE user_id = 'u1'`)
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := inTx(t, owner, c.run)
			if got := sqlState(err); got != c.want || (c.want == "" && err != nil) {
				t.Errorf("SQLSTATE %q, want %q (%v)", got, c.want, err)
			}
		})
	}
}

func TestMigratedCashReturnGrants(t *testing.T) {
	cases := []struct {
		role, stmt string
		allowed    bool
	}{
		{"points_app", `INSERT INTO migrated_cash_returns SELECT * FROM migrated_cash_returns WHERE false`, true},
		{"points_app", `SELECT count(*) FROM migrated_cash_returns`, true},
		{"points_app", `UPDATE migrated_cash_returns SET returned_at = now() WHERE false`, false},
		{"points_app", `DELETE FROM migrated_cash_returns WHERE false`, false},
		{"points_report", `SELECT count(*) FROM migrated_cash_returns`, true},
		{"points_admin", `SELECT count(*) FROM migrated_cash_returns`, false},
	}
	for _, c := range cases {
		t.Run(c.role+": "+c.stmt, func(t *testing.T) {
			_, err := roles[c.role].Exec(context.Background(), c.stmt)
			switch {
			case c.allowed && err != nil:
				t.Errorf("refused: %v", err)
			case !c.allowed && sqlState(err) != noPrivilege:
				t.Errorf("SQLSTATE %q, want %q (%v)", sqlState(err), noPrivilege, err)
			}
		})
	}
}

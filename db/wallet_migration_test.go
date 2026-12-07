package db_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/testpg"
)

// Migration 00019: a wallet_migrations record must repeat the Spec B.0 arithmetic and name the
// user's own migration entry and creator row; it never changes, and points_app may only append it.
func TestWalletMigrationRules(t *testing.T) {
	testpg.DSN(t)
	const record = `INSERT INTO wallet_migrations (user_id, old_balance, creator_points, creator_lak, new_points, shortfall,
		creator_lak_carried, entry_id, creator_earning_id, migrated_at) VALUES ('u1', $1, $2, $3, $4, $5, $6, $7, $8, now())`
	// entry writes u1's migration entry of amount points (or another entry when ruleKey is given).
	entry := func(tx pgx.Tx, amount int, ruleKey string) (int64, error) {
		var id int64
		err := tx.QueryRow(context.Background(), `INSERT INTO point_entries (user_id, type, category, amount, rule_key, action_day,
			reason, source_type, source_id) VALUES ('u1', 'earn', 'admin', $1, $2, '2026-12-10', 'migration_x10', 'migration', 'u1')
			RETURNING id`, amount, ruleKey).Scan(&id)
		return id, err
	}
	creator := func(tx pgx.Tx, lak int) (int64, error) {
		var id int64
		err := tx.QueryRow(context.Background(), `INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, reason,
			created_by, created_at) VALUES ('u1', 'migration', $1, 'migration:u1', 'old creator points', 'migration', now())
			RETURNING id`, lak).Scan(&id)
		return id, err
	}
	const key = "migration:u1:earn:u1:1"
	// full writes 100 old points with 30 creator points worth 2500 LAK: 700 points and 2500 LAK.
	full := func(tx pgx.Tx) error {
		e, err := entry(tx, 700, key)
		if err != nil {
			return err
		}
		c, err := creator(tx, 2500)
		if err != nil {
			return err
		}
		return exec(tx, record, 100, 30, 2500, 700, 0, 2500, e, c)
	}
	cases := []struct {
		name string
		want string
		run  func(tx pgx.Tx) error
	}{
		{"a record with its entry and creator row", "", full},
		{"a shortfall with no entry and no creator row", "", func(tx pgx.Tx) error {
			return exec(tx, record, 0, 10, 900, 0, 10, 0, nil, nil)
		}},
		{"new points that are not (balance - creator points) x 10", checkViolation, func(tx pgx.Tx) error {
			e, err := entry(tx, 900, key)
			if err != nil {
				return err
			}
			return exec(tx, record, 100, 0, 0, 900, 0, 0, e, nil)
		}},
		{"creator cash that ignores the shortfall", checkViolation, func(tx pgx.Tx) error {
			c, err := creator(tx, 900)
			if err != nil {
				return err
			}
			return exec(tx, record, 0, 10, 900, 0, 10, 900, nil, c)
		}},
		{"points with no entry", checkViolation, func(tx pgx.Tx) error {
			return exec(tx, record, 100, 0, 0, 1000, 0, 0, nil, nil)
		}},
		{"an entry that is not the migration entry", checkViolation, func(tx pgx.Tx) error {
			e, err := entry(tx, 1000, "post:p1:earn:u1:1")
			if err != nil {
				return err
			}
			return exec(tx, record, 100, 0, 0, 1000, 0, 0, e, nil)
		}},
		{"a creator row of another amount", checkViolation, func(tx pgx.Tx) error {
			c, err := creator(tx, 2400)
			if err != nil {
				return err
			}
			return exec(tx, record, 30, 30, 2500, 0, 0, 2500, nil, c)
		}},
		{"a user migrated twice", uniqueViolation, func(tx pgx.Tx) error {
			if err := exec(tx, record, 0, 0, 0, 0, 0, 0, nil, nil); err != nil {
				return err
			}
			return exec(tx, record, 0, 0, 0, 0, 0, 0, nil, nil)
		}},
		{"a stored record is changed", restrictViolation, func(tx pgx.Tx) error {
			if err := full(tx); err != nil {
				return err
			}
			return exec(tx, `UPDATE wallet_migrations SET migrated_at = now() WHERE user_id = 'u1'`)
		}},
		{"a stored record is deleted", restrictViolation, func(tx pgx.Tx) error {
			if err := full(tx); err != nil {
				return err
			}
			return exec(tx, `DELETE FROM wallet_migrations WHERE user_id = 'u1'`)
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

func TestWalletMigrationGrants(t *testing.T) {
	testpg.DSN(t)
	cases := []struct {
		role, stmt string
		allowed    bool
	}{
		{"points_app", `INSERT INTO wallet_migrations SELECT * FROM wallet_migrations WHERE false`, true},
		{"points_app", `SELECT count(*) FROM wallet_migrations`, true},
		{"points_app", `UPDATE wallet_migrations SET migrated_at = now() WHERE false`, false},
		{"points_app", `DELETE FROM wallet_migrations WHERE false`, false},
		{"points_admin", `SELECT count(*) FROM wallet_migrations`, false},
		{"points_report", `SELECT count(*) FROM wallet_migrations`, false},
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

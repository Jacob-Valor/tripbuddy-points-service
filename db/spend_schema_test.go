package db_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib" // "pgx" database/sql driver for goose

	"github.com/paperplanehq/tripbuddy-points-service/db"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/testpg"
)

// Migration 00014 holds the Phase 1a money tables before any code writes them. These tests prove
// the rules the voucher and creator-cash code will rely on: what the database refuses, and which
// role may write what (db/roles.sql).

var owner *pgxpool.Pool
var roles = map[string]*pgxpool.Pool{}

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
		if owner, err = pgxpool.New(ctx, dsn); err != nil {
			return err
		}
		for _, r := range []string{"points_app", "points_admin", "points_report"} {
			if _, err := conn.ExecContext(ctx, fmt.Sprintf("ALTER ROLE %s PASSWORD '%s'", r, r)); err != nil {
				return err
			}
			if roles[r], err = pgxpool.New(ctx, testpg.WithUser(dsn, r, r)); err != nil {
				return err
			}
		}
		return nil
	}))
}

const (
	checkViolation    = "23514"
	restrictViolation = "23001"
	uniqueViolation   = "23505"
	noPrivilege       = "42501"
)

var issued = time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)

// inTx runs fn in a transaction that is always rolled back, so every case starts from the same data.
func inTx(t *testing.T, pool *pgxpool.Pool, fn func(tx pgx.Tx) error) error {
	t.Helper()
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	return fn(tx)
}

func sqlState(err error) string {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.Code
	}
	return ""
}

func exec(tx pgx.Tx, q string, args ...any) error {
	_, err := tx.Exec(context.Background(), q, args...)
	return err
}

// issue writes a reward, the user's spend entry and the voucher it pays for, the way the spend API
// will: the voucher id is taken first so the entry's rule_key can name it.
func issue(tx pgx.Tx, user string, cost, face, share, minBill int) (int64, error) {
	ctx := context.Background()
	if err := exec(tx, `INSERT INTO reward_snapshots (reward_id, vendor_id, cost_points, face_value_lak, tripbuddy_share_lak,
		funded_by, min_bill_lak, min_age, version, updated_at) VALUES ('r1', 'v1', $1, $2, $3, 'tripbuddy', $4, 13, 1, $5)
		ON CONFLICT DO NOTHING`, cost, face, share, minBill, issued); err != nil {
		return 0, err
	}
	var id int64
	if err := tx.QueryRow(ctx, `SELECT nextval('vouchers_id_seq')`).Scan(&id); err != nil {
		return 0, err
	}
	var entry int64
	if err := tx.QueryRow(ctx, `INSERT INTO point_entries (user_id, type, amount, rule_key, action_day, reason, source_type, source_id)
		VALUES ($1, 'spend', $2, $3, '2026-12-01', 'voucher', 'voucher', $4) RETURNING id`,
		user, -cost, fmt.Sprintf("voucher:%d:spend:%s:1", id, user), fmt.Sprint(id)).Scan(&entry); err != nil {
		return 0, err
	}
	return id, exec(tx, `INSERT INTO vouchers (id, user_id, reward_id, vendor_id, code, cost_points, face_value_lak,
		tripbuddy_share_lak, funded_by, min_bill_lak, spend_entry_id, issued_at, expires_at, status)
		VALUES ($1, $2, 'r1', 'v1', $3, $4, $5, $6, 'tripbuddy', $7, $8, $9::timestamptz, $9::timestamptz + interval '30 days', 'issued')`,
		id, user, fmt.Sprintf("A%09d", id), cost, face, share, minBill, entry, issued)
}

// scan records a redeem request for voucher id with the given bill.
func scan(tx pgx.Tx, id int64, scanID string, bill int, result string, at time.Time) error {
	return exec(tx, `INSERT INTO voucher_scans (scan_id, request_sha256, code, voucher_id, vendor_id, staff_user_id,
		bill_amount_lak, received_at, result) VALUES ($1, decode(repeat('ab', 32), 'hex'), $2, $3, 'v1', 'staff1', $4, $5, $6)`,
		scanID, fmt.Sprintf("A%09d", id), id, bill, at, result)
}

const scanA, scanB = "00000000-0000-0000-0000-00000000000a", "00000000-0000-0000-0000-00000000000b"

func TestVoucherRules(t *testing.T) {
	testpg.DSN(t)
	redeemAt := issued.Add(time.Hour)
	cases := []struct {
		name string
		want string // SQLSTATE of the refusal; "" = accepted
		run  func(tx pgx.Tx) error
	}{
		{"a voucher paid by its own spend entry is issued", "", func(tx pgx.Tx) error {
			_, err := issue(tx, "u1", 100, 50_000, 50_000, 0)
			return err
		}},
		{"a voucher inserted already redeemed", checkViolation, func(tx pgx.Tx) error {
			id, err := issue(tx, "u1", 100, 50_000, 50_000, 0)
			if err != nil {
				return err
			}
			return exec(tx, `INSERT INTO vouchers (user_id, reward_id, vendor_id, code, cost_points, face_value_lak, tripbuddy_share_lak,
				funded_by, min_bill_lak, issued_at, expires_at, status, closed_at) SELECT user_id, reward_id, vendor_id, 'B000000000',
				0, face_value_lak, tripbuddy_share_lak, 'wheel_budget', 0, issued_at, expires_at, 'redeemed', issued_at FROM vouchers WHERE id = $1`, id)
		}},
		{"a spend entry for another amount pays for no voucher", checkViolation, func(tx pgx.Tx) error {
			id, err := issue(tx, "u1", 100, 50_000, 50_000, 0)
			if err != nil {
				return err
			}
			return exec(tx, `INSERT INTO vouchers (user_id, reward_id, vendor_id, code, cost_points, face_value_lak, tripbuddy_share_lak,
				funded_by, min_bill_lak, spend_entry_id, issued_at, expires_at, status)
				SELECT 'u1', 'r1', 'v1', 'C000000000', 999, 50000, 50000, 'tripbuddy', 0, spend_entry_id, issued_at, expires_at, 'issued'
				FROM vouchers WHERE id = $1`, id)
		}},
		{"Tripbuddy-funded but Tripbuddy pays less than the face value", checkViolation, func(tx pgx.Tx) error {
			_, err := issue(tx, "u1", 100, 50_000, 20_000, 0)
			return err
		}},
		{"a wheel prize that charges points", checkViolation, func(tx pgx.Tx) error {
			if _, err := issue(tx, "u1", 100, 50_000, 50_000, 0); err != nil {
				return err
			}
			return exec(tx, `INSERT INTO vouchers (user_id, reward_id, vendor_id, code, cost_points, face_value_lak, tripbuddy_share_lak,
				funded_by, min_bill_lak, issued_at, expires_at, status)
				VALUES ('u1', 'r1', 'v1', 'W000000000', 100, 50000, 50000, 'wheel_budget', 0, $1::timestamptz, $1::timestamptz + interval '7 days', 'issued')`, issued)
		}},
		{"a wheel prize costs no points and has no spend entry", "", func(tx pgx.Tx) error {
			if _, err := issue(tx, "u1", 100, 50_000, 50_000, 0); err != nil {
				return err
			}
			return exec(tx, `INSERT INTO vouchers (user_id, reward_id, vendor_id, code, cost_points, face_value_lak, tripbuddy_share_lak,
				funded_by, min_bill_lak, issued_at, expires_at, status)
				VALUES ('u1', 'r1', 'v1', 'W000000000', 0, 50000, 50000, 'wheel_budget', 0, $1::timestamptz, $1::timestamptz + interval '7 days', 'issued')`, issued)
		}},
		{"the copied price changes after issue", restrictViolation, func(tx pgx.Tx) error {
			id, err := issue(tx, "u1", 100, 50_000, 50_000, 0)
			if err != nil {
				return err
			}
			return exec(tx, `UPDATE vouchers SET face_value_lak = 90000, tripbuddy_share_lak = 90000 WHERE id = $1`, id)
		}},
		{"a user cancel more than 24 h after issue", checkViolation, func(tx pgx.Tx) error {
			id, err := issue(tx, "u1", 100, 50_000, 50_000, 0)
			if err != nil {
				return err
			}
			return exec(tx, `UPDATE vouchers SET status = 'cancelled', cancel_reason = 'user', closed_at = issued_at + interval '25 hours' WHERE id = $1`, id)
		}},
		{"a closed voucher changes again", restrictViolation, func(tx pgx.Tx) error {
			id, err := issue(tx, "u1", 100, 50_000, 50_000, 0)
			if err != nil {
				return err
			}
			if err := exec(tx, `UPDATE vouchers SET status = 'cancelled', cancel_reason = 'user', closed_at = issued_at + interval '1 hour' WHERE id = $1`, id); err != nil {
				return err
			}
			return exec(tx, `UPDATE vouchers SET cancel_reason = 'vendor_closed' WHERE id = $1`, id)
		}},
		{"a voucher is deleted", restrictViolation, func(tx pgx.Tx) error {
			id, err := issue(tx, "u1", 100, 50_000, 50_000, 0)
			if err != nil {
				return err
			}
			return exec(tx, `DELETE FROM vouchers WHERE id = $1`, id)
		}},
		{"a redeem on a bill under the minimum", checkViolation, func(tx pgx.Tx) error {
			id, err := issue(tx, "u1", 100, 50_000, 50_000, 100_000)
			if err != nil {
				return err
			}
			if err := scan(tx, id, scanA, 60_000, "redeemed", redeemAt); err != nil {
				return err
			}
			return exec(tx, `UPDATE vouchers SET status = 'redeemed', closed_at = $2, scan_id = $3, bill_amount_lak = 60000, received_at = $2 WHERE id = $1`, id, redeemAt, scanA)
		}},
		{"a redeem with its own redeemed scan", "", func(tx pgx.Tx) error {
			id, err := issue(tx, "u1", 100, 50_000, 50_000, 100_000)
			if err != nil {
				return err
			}
			if err := scan(tx, id, scanA, 120_000, "redeemed", redeemAt); err != nil {
				return err
			}
			return exec(tx, `UPDATE vouchers SET status = 'redeemed', closed_at = $2, scan_id = $3, bill_amount_lak = 120000, received_at = $2 WHERE id = $1`, id, redeemAt, scanA)
		}},
		{"a redeem that points at a refused scan", checkViolation, func(tx pgx.Tx) error {
			id, err := issue(tx, "u1", 100, 50_000, 50_000, 0)
			if err != nil {
				return err
			}
			if err := scan(tx, id, scanA, 120_000, "bill_too_low", redeemAt); err != nil {
				return err
			}
			return exec(tx, `UPDATE vouchers SET status = 'redeemed', closed_at = $2, scan_id = $3, bill_amount_lak = 120000, received_at = $2 WHERE id = $1`, id, redeemAt, scanA)
		}},
		{"a second redeemed scan for one voucher", uniqueViolation, func(tx pgx.Tx) error {
			id, err := issue(tx, "u1", 100, 50_000, 50_000, 0)
			if err != nil {
				return err
			}
			if err := scan(tx, id, scanA, 120_000, "redeemed", redeemAt); err != nil {
				return err
			}
			return scan(tx, id, scanB, 120_000, "redeemed", redeemAt.Add(time.Minute))
		}},
		{"a stored scan is changed", restrictViolation, func(tx pgx.Tx) error {
			id, err := issue(tx, "u1", 100, 50_000, 50_000, 0)
			if err != nil {
				return err
			}
			if err := scan(tx, id, scanA, 120_000, "already_redeemed", redeemAt); err != nil {
				return err
			}
			return exec(tx, `UPDATE voucher_scans SET result = 'redeemed' WHERE scan_id = $1`, scanA)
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

func TestCreatorCashRules(t *testing.T) {
	testpg.DSN(t)
	const insert = `INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, post_id, earn_day, metric, quantity,
		rate_lak, payout_batch_id, bank_reference, approval_id, reason, created_by, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, 'system', now())`
	type row struct {
		kind, key     string
		amount        int
		post          any
		day, metric   any
		qty, rate     any
		batch, bank   any
		approval, why any
	}
	postDay := row{kind: "post_day", key: "post_day:p1:2026-12-01", amount: 1250, post: "p1", day: "2026-12-01", metric: "reel_views_40s", qty: 100, rate: "12.5"}
	put := func(tx pgx.Tx, r row) error {
		return exec(tx, insert, "c1", r.kind, r.amount, r.key, r.post, r.day, r.metric, r.qty, r.rate, r.batch, r.bank, r.approval, r.why)
	}
	cases := []struct {
		name string
		want string
		run  func(tx pgx.Tx) error
	}{
		{"a day of post earnings at its rate", "", func(tx pgx.Tx) error { return put(tx, postDay) }},
		{"a post day whose amount is not quantity × rate", checkViolation, func(tx pgx.Tx) error {
			r := postDay
			r.amount = 1300
			return put(tx, r)
		}},
		{"the same post and day twice", uniqueViolation, func(tx pgx.Tx) error {
			if err := put(tx, postDay); err != nil {
				return err
			}
			return put(tx, postDay)
		}},
		{"a payout that adds money", checkViolation, func(tx pgx.Tx) error {
			return put(tx, row{kind: "payout", key: "payout:b1:c1", amount: 5000, batch: "b1", bank: "bcel-1", approval: "a1"})
		}},
		{"a payout with no second approver", checkViolation, func(tx pgx.Tx) error {
			return put(tx, row{kind: "payout", key: "payout:b1:c1", amount: -5000, batch: "b1", bank: "bcel-1"})
		}},
		{"an approved payout with its bank reference", "", func(tx pgx.Tx) error {
			return put(tx, row{kind: "payout", key: "payout:b1:c1", amount: -5000, batch: "b1", bank: "bcel-1", approval: "a1"})
		}},
		{"an adjustment with no reason", checkViolation, func(tx pgx.Tx) error {
			return put(tx, row{kind: "adjustment", key: "adjustment:1", amount: 500, approval: "a1"})
		}},
		{"a stored row is changed", restrictViolation, func(tx pgx.Tx) error {
			if err := put(tx, postDay); err != nil {
				return err
			}
			return exec(tx, `UPDATE creator_earnings SET amount_lak = amount_lak WHERE idempotency_key = $1`, postDay.key)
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

// Each runtime role reaches only what its program needs (db/roles.sql). WHERE false: the privilege
// is checked before any row is read, so no data is needed.
func TestSpendTableGrants(t *testing.T) {
	testpg.DSN(t)
	cases := []struct {
		role, stmt string
		allowed    bool
	}{
		{"points_app", `UPDATE vouchers SET cost_points = 1 WHERE false`, false},
		{"points_app", `UPDATE vouchers SET status = 'expired' WHERE false`, true},
		{"points_app", `UPDATE creator_earnings SET amount_lak = 1 WHERE false`, false},
		{"points_app", `DELETE FROM voucher_scans WHERE false`, false},
		{"points_admin", `INSERT INTO vouchers SELECT * FROM vouchers WHERE false`, false},
		{"points_admin", `UPDATE vouchers SET bill_amount_lak = 1 WHERE false`, false},
		{"points_admin", `UPDATE vouchers SET refund_entry_id = NULL WHERE false`, true},
		{"points_admin", `UPDATE reward_snapshots SET cost_points = 1 WHERE false`, false},
		{"points_report", `INSERT INTO creator_earnings SELECT * FROM creator_earnings WHERE false`, false},
		{"points_report", `SELECT count(*) FROM vouchers`, true},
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

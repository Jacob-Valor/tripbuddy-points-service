package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib" // "pgx" database/sql driver for goose

	"github.com/paperplanehq/tripbuddy-points-service/db"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/testpg"
)

func TestMain(m *testing.M) { os.Exit(testpg.Main(m, nil)) }

var quiet = slog.New(slog.DiscardHandler)

func TestUsageErrors(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://app@localhost:1/points")
	if err := run(context.Background(), quiet, []string{"now"}); err == nil {
		t.Error("arguments: want usage error")
	}
	t.Setenv("DATABASE_URL", "")
	if err := run(context.Background(), quiet, nil); err == nil {
		t.Error("no DATABASE_URL: want error")
	}
	t.Setenv("DATABASE_URL", "postgres://app@127.0.0.1:1/points?connect_timeout=1")
	if err := run(context.Background(), quiet, nil); err == nil || errors.Is(err, errMismatch) {
		t.Errorf("unreachable database: err = %v", err)
	}
}

// TestFailureNamesPlaybook: the exit-1 log line names Playbooks §4.4 (T38).
func TestFailureNamesPlaybook(t *testing.T) {
	var buf bytes.Buffer
	logFailure(slog.New(slog.NewJSONHandler(&buf, nil)), fmt.Errorf("%w: 2 wallets", errMismatch))
	var line struct{ Level, Msg, Error, Playbook string }
	if err := json.Unmarshal(buf.Bytes(), &line); err != nil {
		t.Fatalf("%v: %s", err, buf.String())
	}
	if line.Level != "ERROR" || line.Msg != "reconcile failed" || line.Error != "wallets disagree with the ledger: 2 wallets" ||
		line.Playbook != "§4.4 reconcile exit 1" {
		t.Errorf("failure line %+v", line)
	}
}

// TestReconcile runs as points_app (reads only the v_wallet_ledger_mismatch view): clean → nil,
// a corrupted wallet → errMismatch (exit 1).
func TestReconcile(t *testing.T) {
	ownerURL := testpg.ScratchDB(t, "reconcile_cmd")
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
	t.Setenv("DATABASE_URL", testpg.WithUser(ownerURL, "points_app", "points_app"))

	if err := run(ctx, quiet, nil); err != nil {
		t.Fatalf("empty database: %v", err)
	}
	exec(`INSERT INTO point_entries (user_id, type, category, amount, rule_key, action_day, reason, source_type, source_id, created_at)
	      VALUES ('u1', 'earn', 'create', 10, 'r1', '2026-11-23', 'Post', 'post', 'p1', '2026-11-23T03:00:00Z')`)
	exec(`INSERT INTO wallets (user_id, balance, last_activity_at) VALUES ('u1', 10, '2026-11-23T03:00:00Z')`)
	if err := run(ctx, quiet, nil); err != nil {
		t.Fatalf("consistent: %v", err)
	}
	exec(`UPDATE wallets SET balance = 15 WHERE user_id = 'u1'`)
	if err := run(ctx, quiet, nil); !errors.Is(err, errMismatch) {
		t.Fatalf("corrupted: err = %v, want errMismatch", err)
	}

	// Funder accounts (intent 0028) are checked only while ledger.funder_shadow is on.
	exec(`UPDATE wallets SET balance = 10 WHERE user_id = 'u1'`)
	exec(`INSERT INTO funder_accounts (user_id, funder, lao_day, balance) VALUES ('u1', 'tripbuddy', '2026-11-23', 7)`)
	if err := run(ctx, quiet, nil); err != nil {
		t.Fatalf("switch off (migration default): %v", err)
	}
	// Turning it on needs an empty funder_accounts (00022), as the runbook clears it.
	exec(`DELETE FROM funder_accounts`)
	exec(`UPDATE kill_switches SET off = false WHERE key = 'ledger.funder_shadow'`)
	exec(`INSERT INTO funder_accounts (user_id, funder, lao_day, balance) VALUES ('u1', 'tripbuddy', '2026-11-23', 7)`)
	if err := run(ctx, quiet, nil); !errors.Is(err, errFunderMismatch) {
		t.Fatalf("switch on, 7 of 10: err = %v, want errFunderMismatch", err)
	}
	exec(`UPDATE funder_accounts SET balance = 10 WHERE user_id = 'u1'`)
	// The wallet agrees, but no entry move explains the 10 points (intent 0033).
	if err := run(ctx, quiet, nil); !errors.Is(err, errFunderMismatch) {
		t.Fatalf("switch on, account without moves: err = %v, want errFunderMismatch", err)
	}
	exec(`INSERT INTO entry_moves (entry_id, seq, from_account, to_account, funder, amount, created_at)
	      SELECT id, 1, 'budget:content', 'user:u1:tripbuddy', 'tripbuddy', 10, created_at FROM point_entries WHERE rule_key = 'r1'`)
	if err := run(ctx, quiet, nil); err != nil {
		t.Fatalf("switch on, consistent: %v", err)
	}

	// Budgets (intent 0030): slices = approved issue log − earn draws; a gap draws nothing.
	exec(`INSERT INTO issue_log (kind, account_id, amount, lak_paid, reason, requested_by, created_at, status, decided_by, decided_at)
	      VALUES ('issue', 'budget:content', 160, 0, 'December budget', 'finance_a', now(), 'approved', 'staff_b', now())`)
	exec(`INSERT INTO account_slices (account_id, slice, balance) SELECT 'budget:content', s, 10 FROM generate_series(0, 15) s
	      ON CONFLICT (account_id, slice) DO UPDATE SET balance = 10`)
	exec(`UPDATE account_slices SET balance = 0 WHERE account_id = 'budget:content' AND slice = 3`)
	exec(`INSERT INTO budget_draws (entry_id, account_id, slice, amount) SELECT id, 'budget:content', 3, 10 FROM point_entries WHERE rule_key = 'r1'`)
	if err := run(ctx, quiet, nil); err != nil {
		t.Fatalf("budget consistent: %v", err)
	}
	exec(`UPDATE account_slices SET balance = 11 WHERE account_id = 'budget:content' AND slice = 4`)
	if err := run(ctx, quiet, nil); !errors.Is(err, errAccountMismatch) {
		t.Fatalf("budget holds 1 more than issued: err = %v, want errAccountMismatch", err)
	}
	exec(`UPDATE account_slices SET balance = 10 WHERE account_id = 'budget:content' AND slice = 4`)

	// End accounts (intent 0036): slices = moves in − out + gaps, whatever the switch says.
	exec(`UPDATE account_slices SET balance = 7 WHERE account_id = 'end:expired' AND slice = 2`)
	if err := run(ctx, quiet, nil); !errors.Is(err, errEndMismatch) || errors.Is(err, errAccountMismatch) {
		t.Fatalf("switch on, end:expired holds 7 no move put there: err = %v, want errEndMismatch only", err)
	}

	// One run reports every failing check: a corrupted wallet no longer hides the others.
	exec(`UPDATE account_slices SET balance = 9 WHERE account_id = 'budget:content' AND slice = 5`)
	exec(`UPDATE wallets SET balance = 15 WHERE user_id = 'u1'`)
	err = run(ctx, quiet, nil)
	for _, want := range []error{errMismatch, errAccountMismatch, errFunderMismatch, errEndMismatch} {
		if !errors.Is(err, want) {
			t.Errorf("all four failing: err = %v, want it to include %v", err, want)
		}
	}

	exec(`UPDATE wallets SET balance = 10 WHERE user_id = 'u1'`)
	exec(`UPDATE kill_switches SET off = true WHERE key = 'ledger.funder_shadow'`)
	if err := run(ctx, quiet, nil); !errors.Is(err, errAccountMismatch) {
		t.Fatalf("switch off, budget short: err = %v, want errAccountMismatch", err)
	}
	if err := run(ctx, quiet, nil); !errors.Is(err, errEndMismatch) {
		t.Fatalf("switch off, end:expired holds 7: err = %v, want errEndMismatch", err)
	}

	exec(`UPDATE account_slices SET balance = 10 WHERE account_id = 'budget:content' AND slice = 5`)
	// A gap and the slice it explains: consistent for end:taken_back, so only end:expired fails.
	exec(`INSERT INTO end_slice_gaps (entry_id, account_id, missing) SELECT id, 'end:taken_back', 4 FROM point_entries WHERE rule_key = 'r1'`)
	exec(`UPDATE account_slices SET balance = 4 WHERE account_id = 'end:taken_back' AND slice = 0`)

	// The restart runbook (ops/kill-switches.md) clears the shadow as the schema owner while the
	// switch is off: funder accounts, entry moves, end slice gaps and every end slice, in one
	// transaction; it leaves the append-only triggers on, then turns the switch on (00022 allows it).
	exec(`BEGIN;
	      ALTER TABLE entry_moves DISABLE TRIGGER entry_moves_no_truncate;
	      ALTER TABLE end_slice_gaps DISABLE TRIGGER end_slice_gaps_no_truncate;
	      TRUNCATE funder_accounts, entry_moves, end_slice_gaps;
	      ALTER TABLE end_slice_gaps ENABLE TRIGGER end_slice_gaps_no_truncate;
	      ALTER TABLE entry_moves ENABLE TRIGGER entry_moves_no_truncate;
	      UPDATE account_slices SET balance = 0, updated_at = now() WHERE account_id LIKE 'end:%';
	      COMMIT;`)
	exec(`UPDATE kill_switches SET off = false WHERE key = 'ledger.funder_shadow'`)
	if err := run(ctx, quiet, nil); err != nil {
		t.Fatalf("after the restart runbook: %v", err)
	}
	for _, table := range []string{"entry_moves", "end_slice_gaps"} {
		if _, err := conn.ExecContext(ctx, `TRUNCATE `+table); err == nil {
			t.Fatalf("TRUNCATE %s allowed after the runbook: trigger left disabled", table)
		}
	}

	// Campaign earns (intent 0037): an awarded decision draws its sponsor's slices; one without its
	// draw leaves the account holding more than the issue log minus the awards.
	exec(`INSERT INTO point_accounts (id, kind, unit) VALUES ('sponsor:s_cola', 'sponsor', 'points')`)
	exec(`INSERT INTO campaigns (id, sponsor_account, activity, quota_per_user_day, points_per_action, starts_at, ends_at, status, created_by, created_at)
	      VALUES ('6f1c2b7e-2d1a-4c55-8f0e-5b8f1d2a9c10', 'sponsor:s_cola', 'kiosk_checkin', 25, 10, now(), now() + interval '1 day', 'active', 'bd_a', now())`)
	exec(`INSERT INTO campaign_decisions (user_id, activity_id, campaign_id, lao_day, outcome, amount, entry_id, slice, event_id)
	      SELECT 'u1', 'chk_1', '6f1c2b7e-2d1a-4c55-8f0e-5b8f1d2a9c10', '2026-11-23', 'awarded', 10, id, 3, 'e1' FROM point_entries WHERE rule_key = 'r1'`)
	if err := run(ctx, quiet, nil); !errors.Is(err, errAccountMismatch) {
		t.Fatalf("awarded decision without its slice draw: err = %v, want errAccountMismatch", err)
	}
}

// TestReconcileCreatorCash (intent 0045, migration 00065): a manual creator cash row no approved
// two-person request wrote fails every run until a second person approves a correction naming it;
// a pending or expired correction leaves it failing, and a second approved correction is refused.
// Corrections forged straight into the tables clear nothing: one filed under another creator, and
// one its requester approved (refused by CHECKs, and by the view alone once those are relaxed).
func TestReconcileCreatorCash(t *testing.T) {
	ownerURL := testpg.ScratchDB(t, "reconcile_creator_cash")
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
	exec := func(q string) error {
		_, err := conn.ExecContext(ctx, q)
		return err
	}
	must := func(q string) {
		t.Helper()
		if err := exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	must(`ALTER ROLE points_app PASSWORD 'points_app'`)
	t.Setenv("DATABASE_URL", testpg.WithUser(ownerURL, "points_app", "points_app"))

	// handRow writes a manual c1 row no request wrote, as a forger with table access would.
	handRow := func(approvalID string) {
		t.Helper()
		must(`INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, approval_id, reason, created_by, created_at)
		      VALUES ('c1', 'adjustment', 5000, 'adjustment:` + approvalID + `', '` + approvalID + `', 'written by hand', 'someone', now())`)
	}
	// failing asserts reconcile exits 1 on creator cash and the view lists exactly want
	// ("user kind amount approval_id", by entry id).
	failing := func(step string, want ...string) {
		t.Helper()
		if err := run(ctx, quiet, nil); !errors.Is(err, errUnapprovedCreatorCash) {
			t.Fatalf("%s: err = %v, want errUnapprovedCreatorCash", step, err)
		}
		rows, err := conn.QueryContext(ctx, `SELECT format('%s %s %s %s', user_id, kind, amount_lak, approval_id)
		      FROM v_creator_cash_unapproved ORDER BY entry_id`)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = rows.Close() }()
		var got []string
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			got = append(got, s)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("%s: v_creator_cash_unapproved = %q, want %q", step, got, want)
		}
	}

	handRow("hand")
	failing("creator cash row without a request", "c1 adjustment 5000 hand")

	// request inserts staff_a's pending correction, filed under user, of the c1 row with approvalID.
	request := func(id, user, approvalID string) {
		t.Helper()
		must(`INSERT INTO adjustment_requests (id, user_id, amount, reason, requested_by, requested_at, needs_approval, status, target, creator_kind, corrects_entry_id)
		      VALUES ('` + id + `', '` + user + `', -5000, 'reverses the row written by hand', 'staff_a', now(), true, 'pending', 'creator_cash', 'fraud_deduction',
		      (SELECT id FROM creator_earnings WHERE idempotency_key = 'adjustment:` + approvalID + `'))`)
	}
	// approve writes the correction's own row for user and decides it as decider, as adjust does,
	// in the one implicit transaction of a multi-statement query.
	approve := func(id, user, decider string) error {
		return exec(`INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, approval_id, reason, created_by, created_at)
		      VALUES ('` + user + `', 'fraud_deduction', -5000, 'fraud_deduction:` + id + `', '` + id + `', 'reverses the row written by hand', '` + decider + `', now());
		      UPDATE adjustment_requests SET status = 'approved', decided_by = '` + decider + `', decided_at = now(),
		          creator_entry_id = (SELECT id FROM creator_earnings WHERE idempotency_key = 'fraud_deduction:` + id + `')
		      WHERE id = '` + id + `'`)
	}
	const pending, expired, approved, again = "00000000-0000-0000-0000-0000000000a1", "00000000-0000-0000-0000-0000000000a2",
		"00000000-0000-0000-0000-0000000000a3", "00000000-0000-0000-0000-0000000000a4"
	request(pending, "c1", "hand")
	failing("pending correction", "c1 adjustment 5000 hand")
	request(expired, "c1", "hand")
	must(`UPDATE adjustment_requests SET status = 'expired', decided_by = 'system', decided_at = now(), decision_reason = 'not decided within 72 h'
	      WHERE id = '` + expired + `'`)
	failing("expired correction", "c1 adjustment 5000 hand")
	request(approved, "c1", "hand")
	if err := approve(approved, "c1", "staff_b"); err != nil {
		t.Fatal(err)
	}
	if err := run(ctx, quiet, nil); err != nil {
		t.Fatalf("approved correction: %v", err)
	}
	request(again, "c1", "hand")
	if err := approve(again, "c1", "staff_b"); err == nil || !strings.Contains(err.Error(), "adjustment_requests_corrects_entry_idx") {
		t.Fatalf("second approved correction of the row: err = %v, want the unique index to refuse it", err)
	}

	// A two-person correction filed under c2, with c2's own row, names c1's row: c2's row is
	// approved, c1's stays listed.
	const otherCreator, samePerson, selfApproved = "00000000-0000-0000-0000-0000000000b1", "00000000-0000-0000-0000-0000000000b2",
		"00000000-0000-0000-0000-0000000000b3"
	handRow("other-creator")
	request(otherCreator, "c2", "other-creator")
	if err := approve(otherCreator, "c2", "staff_b"); err != nil {
		t.Fatal(err)
	}
	failing("approved correction under another creator", "c1 adjustment 5000 other-creator")

	// Its requester cannot approve a correction: adjustment_second_person refuses it, and a creator
	// cash request cannot drop needs_approval to escape that CHECK. Withdrawing it is all they can do.
	handRow("same-person")
	request(samePerson, "c1", "same-person")
	if err := approve(samePerson, "c1", "staff_a"); err == nil || !strings.Contains(err.Error(), "adjustment_second_person") {
		t.Fatalf("correction approved by its requester: err = %v, want adjustment_second_person to refuse it", err)
	}
	if err := exec(`UPDATE adjustment_requests SET needs_approval = false WHERE id = '` + samePerson + `'`); err == nil ||
		!strings.Contains(err.Error(), "adjustment_creator_needs_approval") {
		t.Fatalf("creator cash correction without approval: err = %v, want adjustment_creator_needs_approval to refuse it", err)
	}
	must(`UPDATE adjustment_requests SET status = 'withdrawn', decided_by = 'staff_a', decided_at = now() WHERE id = '` + samePerson + `'`)
	failing("correction withdrawn by its requester", "c1 adjustment 5000 other-creator", "c1 adjustment 5000 same-person")

	// The view does not lean on that CHECK (00018: T23 may relax it): without it, a self-approved
	// correction clears nothing and its own row is listed too.
	must(`ALTER TABLE adjustment_requests DROP CONSTRAINT adjustment_second_person`)
	request(selfApproved, "c1", "same-person")
	if err := approve(selfApproved, "c1", "staff_a"); err != nil {
		t.Fatal(err)
	}
	failing("correction approved by its requester", "c1 adjustment 5000 other-creator", "c1 adjustment 5000 same-person",
		"c1 fraud_deduction -5000 "+selfApproved)
}

// TestReconcileVendors (intent 0026): a redeemed voucher with no owed line long after its redeem
// fails reconcile with errVendorMismatch; once posted it passes.
func TestReconcileVendors(t *testing.T) {
	ownerURL := testpg.ScratchDB(t, "reconcile_vendors")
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
	t.Setenv("DATABASE_URL", testpg.WithUser(ownerURL, "points_app", "points_app"))
	exec(`INSERT INTO reward_snapshots (reward_id, vendor_id, cost_points, face_value_lak, tripbuddy_share_lak, funded_by, min_bill_lak, min_age, version, updated_at)
	      VALUES ('r1', 'v1', 1000, 10000, 10000, 'tripbuddy', 0, 13, 1, '2026-11-01T00:00:00Z')`)
	exec(`INSERT INTO vouchers (id, user_id, reward_id, vendor_id, code, cost_points, face_value_lak, tripbuddy_share_lak, funded_by, min_bill_lak,
	      issued_at, expires_at, status) VALUES (1, 'u1', 'r1', 'v1', 'W000000001', 0, 10000, 10000, 'wheel_budget', 0,
	      '2026-11-20T04:00:00Z', '2026-12-20T04:00:00Z', 'issued')`)
	exec(`INSERT INTO voucher_scans (scan_id, request_sha256, code, voucher_id, vendor_id, staff_user_id, bill_amount_lak, received_at, result)
	      VALUES ('00000000-0000-0000-0000-000000000001', decode(repeat('ab', 32), 'hex'), 'W000000001', 1, 'v1', 'staff1', 100000, '2026-11-20T05:00:00Z', 'redeemed')`)
	exec(`UPDATE vouchers SET status = 'redeemed', closed_at = '2026-11-20T05:00:00Z', scan_id = '00000000-0000-0000-0000-000000000001',
	      bill_amount_lak = 100000, received_at = '2026-11-20T05:00:00Z' WHERE id = 1`)
	if err := run(ctx, quiet, nil); !errors.Is(err, errVendorMismatch) {
		t.Fatalf("unposted voucher: err = %v, want errVendorMismatch", err)
	}
	exec(`INSERT INTO point_accounts (id, kind, unit) VALUES ('vendor:v1', 'vendor', 'lak')`)
	exec(`INSERT INTO vendor_payable_entries (account_id, kind, amount_lak, lao_month, idempotency_key, voucher_id, created_at)
	      VALUES ('vendor:v1', 'owed', 10000, '2026-11-01', 'owed:1', 1, now())`)
	if err := run(ctx, quiet, nil); err != nil {
		t.Fatalf("posted: %v", err)
	}
	exec(`INSERT INTO vendor_payment_requests (kind, account_id, month, amount_lak, bank_reference, reason, requested_by, created_at, status, decided_by, decided_at)
	      VALUES ('payment', 'vendor:v1', '2026-11-01', 5000, 'BCEL 1', 'November statement', 'staff_a', now(), 'approved', 'staff_b', now())`)
	if err := run(ctx, quiet, nil); !errors.Is(err, errVendorMismatch) {
		t.Fatalf("approved payment with no paid line: err = %v, want errVendorMismatch", err)
	}
}

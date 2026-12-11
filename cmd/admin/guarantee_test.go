package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/testpg"
)

// guaranteeServer is cmd/admin on a fresh database with its points_admin pool, plus an owner pool
// for what cmd/guarantee and the creator cash close write.
func guaranteeServer(t *testing.T) (*httptest.Server, staffKey, *pgxpool.Pool, *pgxpool.Pool) {
	t.Helper()
	dsn := ownerDB(t)
	key := newStaffKey(t)
	srv, admin, err := newServer(context.Background(), testAdminConfig(testpg.WithUser(dsn, "points_admin", "points_admin"), key.jwks.URL), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	ts := httptest.NewServer(srv.Handler)
	t.Cleanup(ts.Close)
	owner, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(owner.Close)
	return ts, key, owner, admin
}

// execer is a pool or a transaction.
type execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

func ownerExec(t *testing.T, q execer, sql string, args ...any) {
	t.Helper()
	if _, err := q.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%v\n%s", err, sql)
	}
}

// closeMonths writes the run rows of months (first days): each is closed for cmd/guarantee.
func closeMonths(t *testing.T, owner *pgxpool.Pool, months ...string) {
	t.Helper()
	for _, m := range months {
		ownerExec(t, owner, `INSERT INTO creator_month_closes (period_month, budget_lak, cap_lak, reel_rate_lak, reel_floor_lak, photo_rate_lak,
			photo_floor_lak, floor_ratio_num, floor_ratio_den, full_lak, capped_lak, cut_lak, held_lak, final_lak, factor_num, factor_den,
			started_at, finished_at) VALUES ($1, 10000000, 2000000, 5, 3, 1.25, 0.75, 3, 5, 0, 0, 0, 0, 0, 1, 1, now(), now())`, m)
	}
}

// pendingLine is what cmd/guarantee writes for a creator short of the guarantee by topup; held > 0
// adds the month's close line and its budget hold, whose id it returns.
func pendingLine(t *testing.T, owner *pgxpool.Pool, user, month string, topup, held int64) int64 {
	t.Helper()
	ownerExec(t, owner, `INSERT INTO creators (user_id, version, updated_at) VALUES ($1, 1, now()) ON CONFLICT DO NOTHING`, user)
	ownerExec(t, owner, `INSERT INTO guarantee_lines (user_id, period_month, posts, earned_lak, guarantee_lak, topup_lak, outcome, created_at)
		VALUES ($1, $2, 8, 150000 - $3::bigint, 150000, $3, 'pending', now())`, user, month, topup)
	if held == 0 {
		return 0
	}
	ownerExec(t, owner, `INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, period_month, created_by, created_at)
		VALUES ($1, 'month_close', 0, format('month_close:%s:%s', $1::text, to_char($2::date, 'YYYY-MM')), $2, 'creatorclose', now())`, user, month)
	ownerExec(t, owner, `INSERT INTO creator_month_lines (period_month, user_id, full_lak, capped_lak, cut_lak, held_lak, final_lak, estimate_lak,
		month_close_entry_id, created_at) VALUES ($2, $1, $3, $3, $3, $3, 0, 0,
		(SELECT id FROM creator_earnings WHERE idempotency_key = format('month_close:%s:%s', $1::text, to_char($2::date, 'YYYY-MM'))), now())`, user, month, held)
	var id int64
	if err := owner.QueryRow(context.Background(), `INSERT INTO creator_budget_holds (period_month, user_id, amount_lak, created_at)
		VALUES ($1, $2, $3, now()) RETURNING id`, month, user, held).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// approvedLine is a line someone approved earlier, with its guarantee_topup row.
func approvedLine(t *testing.T, q execer, user, month string, topup int64) {
	t.Helper()
	ownerExec(t, q, `INSERT INTO creators (user_id, version, updated_at) VALUES ($1, 1, now()) ON CONFLICT DO NOTHING`, user)
	ownerExec(t, q, `INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, period_month, approval_id, reason, created_by, created_at)
		VALUES ($1, 'guarantee_topup', $3, format('guarantee_topup:%s:%s', $1::text, to_char($2::date, 'YYYY-MM')), $2,
		format('guarantee_topup:%s:%s', $1::text, to_char($2::date, 'YYYY-MM')), 'Founding Creator guarantee', 'staff-z', now())`, user, month, topup)
	ownerExec(t, q, `INSERT INTO guarantee_lines (user_id, period_month, posts, earned_lak, guarantee_lak, topup_lak, outcome, entry_id, decided_by, decided_at, created_at)
		VALUES ($1, $2, 8, 150000 - $3::bigint, 150000, $3, 'approved',
		(SELECT id FROM creator_earnings WHERE idempotency_key = format('guarantee_topup:%s:%s', $1::text, to_char($2::date, 'YYYY-MM'))), 'staff-z', now(), now())`, user, month, topup)
}

func errorCode(env map[string]any) any {
	e, _ := env["error"].(map[string]any)
	return e["code"]
}

func scalar(t *testing.T, owner *pgxpool.Pool, sql string, args ...any) string {
	t.Helper()
	var s string
	if err := owner.QueryRow(context.Background(), sql, args...).Scan(&s); err != nil {
		t.Fatalf("%v\n%s", err, sql)
	}
	return s
}

// TestGuaranteeReviewEndToEnd (intent 0044 req. 3, 9-13) through cmd/admin as points_admin: the
// month view, the switch, the caller's own line, the approval with its guarantee_topup row and
// audit row (once on a retry), the exclusion with its reason, the summary, and the 0045 hold release
// refused while the line is pending, then netted by the top-up.
func TestGuaranteeReviewEndToEnd(t *testing.T) {
	ts, key, owner, admin := guaranteeServer(t)
	closeMonths(t, owner, "2027-01-01")
	hold := pendingLine(t, owner, "c1", "2027-01-01", 50_000, 70_000)
	pendingLine(t, owner, "c2", "2027-01-01", 30_000, 0)
	pendingLine(t, owner, "staff-b", "2027-01-01", 10_000, 0)
	ownerExec(t, owner, `INSERT INTO creator_eligibility (user_id, version, effective_on, occurred_at, payout_ready, founding_from, founding_until, event_id, received_at)
		VALUES ('c1', 1, '2026-12-17', '2026-12-17T03:00:00Z', false, '2026-12-17', '2027-12-16', 'elig-c1', now())`)

	reader := key.token(t, "staff-r", 0, "bp.read")
	approver := key.token(t, "staff-b", 0, "bp.read", "bp.approve")
	stale := key.token(t, "staff-b", 6*time.Minute, "bp.read", "bp.approve")
	excluder := key.token(t, "staff-d", 0, "bp.read", "bp.approve")
	requester := key.token(t, "staff-a", 0, "bp.read", "bp.adjust")
	releaser := key.token(t, "staff-c", 0, "bp.read", "bp.approve")
	approve := func(tok, user string) (int, map[string]any) {
		return do(t, ts.URL, http.MethodPost, "/api/v1/admin/guarantee/2027-01/lines/"+user+"/approve", tok, "")
	}

	status, env := do(t, ts.URL, http.MethodGet, "/api/v1/admin/guarantee/2027-01", reader, "")
	data, _ := env["data"].(map[string]any)
	totals, _ := data["totals"].(map[string]any)
	if status != http.StatusOK || data["switch_on"] != false || len(data["lines"].([]any)) != 3 || totals["pending_lak"] != float64(90_000) ||
		totals["month_cap_lak"] != float64(1_500_000) {
		t.Fatalf("month: %d %v", status, env)
	}
	if status, env := do(t, ts.URL, http.MethodGet, "/api/v1/admin/guarantee/2027-02", reader, ""); status != http.StatusNotFound {
		t.Errorf("a month without lines: %d %v", status, env)
	}
	if status, env := approve(reader, "c1"); status != http.StatusForbidden {
		t.Errorf("reader approves: %d %v", status, env)
	}
	if status, env := approve(stale, "c1"); status != http.StatusForbidden || errorCode(env) != "STEP_UP_REQUIRED" {
		t.Errorf("stale sign-in approves: %d %v", status, env)
	}
	if status, env := approve(approver, "c1"); status != http.StatusConflict || errorCode(env) != "GUARANTEE_OFF" {
		t.Errorf("switch off: %d %v", status, env)
	}
	ownerExec(t, owner, `UPDATE kill_switches SET off = false WHERE key = 'creator.guarantee'`)

	// 0045's hold release waits for the line (req. 13).
	status, env = do(t, ts.URL, http.MethodPost, "/api/v1/admin/adjustments", requester,
		`{"user_id":"c1","amount":70000,"reason":"budget allows the held cash now","target":"creator_cash","creator_kind":"hold_release","hold_id":`+strconv.FormatInt(hold, 10)+`}`)
	if status != http.StatusCreated {
		t.Fatalf("release request: %d %v", status, env)
	}
	release := env["data"].(map[string]any)["id"].(string)
	if status, env := do(t, ts.URL, http.MethodPost, "/api/v1/admin/adjustments/"+release+"/approve", releaser, `{}`); status != http.StatusConflict ||
		errorCode(env) != "GUARANTEE_PENDING" {
		t.Fatalf("release with a pending line: %d %v", status, env)
	}

	if status, env := approve(approver, "staff-b"); status != http.StatusForbidden || errorCode(env) != "SELF_ADJUSTMENT" {
		t.Errorf("own line: %d %v", status, env)
	}
	status, env = approve(approver, "c1")
	line, _ := env["data"].(map[string]any)
	if status != http.StatusOK || line["outcome"] != "approved" || line["decided_by"] != "staff-b" || line["entry_id"] == nil {
		t.Fatalf("approve: %d %v", status, env)
	}
	if status, env := approve(approver, "c1"); status != http.StatusConflict || errorCode(env) != "GUARANTEE_LINE_DECIDED" {
		t.Errorf("retry: %d %v", status, env)
	}
	if got := scalar(t, owner, `SELECT format('%s %s %s %s %s', count(*), sum(amount_lak), min(approval_id), min(created_by), min(id))
		FROM creator_earnings WHERE user_id = 'c1' AND kind = 'guarantee_topup'`); got != fmt.Sprintf("1 50000 guarantee_topup:c1:2027-01 staff-b %d", int64(line["entry_id"].(float64))) {
		t.Errorf("guarantee_topup rows: %s", got)
	}
	if got := scalar(t, owner, `SELECT format('%s %s', count(*), min(actor)) FROM audit_log WHERE action = 'guarantee.approved' AND subject_id = 'c1:2027-01'`); got != "1 staff-b" {
		t.Errorf("approve audit: %s", got)
	}

	// The release now pays H − min(H, T) = 70,000 − 50,000.
	if status, env := do(t, ts.URL, http.MethodPost, "/api/v1/admin/adjustments/"+release+"/approve", releaser, `{}`); status != http.StatusOK {
		t.Fatalf("release after the top-up: %d %v", status, env)
	}
	if got := scalar(t, owner, `SELECT format('%s %s', count(*), sum(amount_lak)) FROM creator_earnings WHERE user_id = 'c1' AND kind = 'hold_release'`); got != "1 20000" {
		t.Errorf("netted release: %s", got)
	}

	if status, env := do(t, ts.URL, http.MethodPost, "/api/v1/admin/guarantee/2027-01/lines/c2/exclude", excluder, `{"reason":"gam"}`); status != http.StatusUnprocessableEntity ||
		errorCode(env) != "REASON_REQUIRED" {
		t.Errorf("short reason: %d %v", status, env)
	}
	status, env = do(t, ts.URL, http.MethodPost, "/api/v1/admin/guarantee/2027-01/lines/c2/exclude", excluder, `{"reason":"eight near-empty posts"}`)
	if line, _ := env["data"].(map[string]any); status != http.StatusOK || line["outcome"] != "excluded" || line["reason"] != "eight near-empty posts" || line["entry_id"] != nil {
		t.Fatalf("exclude: %d %v", status, env)
	}
	if got := scalar(t, owner, `SELECT format('%s %s', count(*), min(reason)) FROM audit_log WHERE action = 'guarantee.excluded' AND subject_id = 'c2:2027-01'`); got != "1 eight near-empty posts" {
		t.Errorf("exclude audit: %s", got)
	}
	if n := scalar(t, owner, `SELECT count(*)::text FROM creator_earnings WHERE user_id = 'c2'`); n != "0" {
		t.Errorf("an exclusion wrote %s rows", n)
	}

	status, env = do(t, ts.URL, http.MethodGet, "/api/v1/admin/guarantee/creators", reader, "")
	sum, _ := env["data"].(map[string]any)
	creators, _ := sum["creators"].([]any)
	if status != http.StatusOK || sum["approved_creators"] != float64(1) || sum["approved_lak"] != float64(50_000) || len(creators) != 3 {
		t.Fatalf("summary: %d %v", status, env)
	}
	c1 := creators[0].(map[string]any)
	months := c1["months"].([]any)
	if c1["user_id"] != "c1" || c1["founding_from"] != "2026-12-17" || len(c1["guarantee_months"].([]any)) != 6 || c1["approved_count"] != float64(1) ||
		months[0].(map[string]any)["outcome"] != "approved" || months[1].(map[string]any)["outcome"] != nil {
		t.Errorf("c1 = %v", c1)
	}

	// A decided line never moves again; points_admin cannot delete one.
	if _, err := owner.Exec(context.Background(), `UPDATE guarantee_lines SET outcome = 'pending', entry_id = NULL, decided_by = NULL, decided_at = NULL WHERE user_id = 'c1'`); err == nil {
		t.Error("an approved line went back to pending")
	}
	if _, err := admin.Exec(context.Background(), `DELETE FROM guarantee_lines WHERE user_id = 'c2'`); err == nil {
		t.Error("points_admin deleted a line")
	}
	if _, err := admin.Exec(context.Background(), `UPDATE guarantee_lines SET topup_lak = 150000 WHERE user_id = 'staff-b'`); err == nil {
		t.Error("points_admin changed a top-up")
	}
}

// TestGuaranteeLimitHoldsConcurrentApprovals (req. 9.2, 9.6): an approval waits for the guarantee
// lock, so with nine creators approved it cannot approve a tenth and an eleventh together; it sees
// the tenth and answers GUARANTEE_LIMIT. A seventh top-up of one creator is refused too.
func TestGuaranteeLimitHoldsConcurrentApprovals(t *testing.T) {
	ts, key, owner, _ := guaranteeServer(t)
	closeMonths(t, owner, "2027-01-01", "2027-02-01", "2027-03-01", "2027-04-01", "2027-05-01", "2027-06-01", "2027-07-01")
	ownerExec(t, owner, `UPDATE kill_switches SET off = false WHERE key = 'creator.guarantee'`)
	for i := range 9 {
		approvedLine(t, owner, fmt.Sprintf("old-%d", i), "2027-01-01", 10_000)
	}
	pendingLine(t, owner, "late", "2027-02-01", 10_000, 0)
	approver := key.token(t, "staff-b", 0, "bp.read", "bp.approve")

	holder, err := owner.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(context.Background()) }()
	ownerExec(t, holder, `SELECT pg_advisory_xact_lock(420044, 0)`)
	approvedLine(t, holder, "tenth", "2027-03-01", 10_000)

	type result struct {
		status int
		env    map[string]any
	}
	done := make(chan result, 1)
	go func() {
		status, env := do(t, ts.URL, http.MethodPost, "/api/v1/admin/guarantee/2027-02/lines/late/approve", approver, "")
		done <- result{status, env}
	}()
	select {
	case r := <-done:
		t.Fatalf("the approval did not wait for the guarantee lock: %d %v", r.status, r.env)
	case <-time.After(300 * time.Millisecond):
	}
	if err := holder.Commit(context.Background()); err != nil {
		t.Fatal(err)
	}
	if r := <-done; r.status != http.StatusConflict || errorCode(r.env) != "GUARANTEE_LIMIT" {
		t.Fatalf("eleventh creator: %d %v", r.status, r.env)
	}
	if n := scalar(t, owner, `SELECT count(DISTINCT user_id)::text FROM guarantee_lines WHERE outcome = 'approved'`); n != "10" {
		t.Errorf("approved creators %s", n)
	}

	for i, m := range []string{"2027-01-01", "2027-02-01", "2027-03-01", "2027-04-01", "2027-05-01", "2027-06-01"} {
		if i > 0 {
			approvedLine(t, owner, "old-0", m, 10_000)
		}
	}
	pendingLine(t, owner, "old-0", "2027-07-01", 10_000, 0)
	if status, env := do(t, ts.URL, http.MethodPost, "/api/v1/admin/guarantee/2027-07/lines/old-0/approve", approver, ""); status != http.StatusConflict ||
		errorCode(env) != "GUARANTEE_LIMIT" {
		t.Errorf("seventh top-up: %d %v", status, env)
	}
}

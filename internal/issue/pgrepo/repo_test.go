package pgrepo_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib" // "pgx" database/sql driver for goose

	"github.com/paperplanehq/tripbuddy-points-service/db"
	"github.com/paperplanehq/tripbuddy-points-service/internal/issue"
	"github.com/paperplanehq/tripbuddy-points-service/internal/issue/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/testpg"
)

// pool connects as points_admin, the staff API's role, so the tests also prove its grants.
var pool, owner *pgxpool.Pool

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
		if _, err := conn.ExecContext(ctx, `ALTER ROLE points_admin PASSWORD 'points_admin'`); err != nil {
			return err
		}
		if owner, err = pgxpool.New(ctx, dsn); err != nil {
			return err
		}
		pool, err = pgxpool.New(ctx, testpg.WithUser(dsn, "points_admin", "points_admin"))
		return err
	}))
}

var at = time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)

var seq atomic.Int64

func sponsor() string { return fmt.Sprintf("sponsor:s_%d_%d", time.Now().UnixNano(), seq.Add(1)) }

func service() *issue.Service {
	return issue.NewService(pgrepo.New(pool), func() time.Time { return at })
}

func balance(t *testing.T, account string) int {
	t.Helper()
	var n int
	if err := owner.QueryRow(context.Background(), `SELECT COALESCE((SELECT balance FROM account_balances WHERE account_id = $1), 0)`, account).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func code(err error) string {
	if e, ok := apperr.As(err); ok {
		return e.Code
	}
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.Code
	}
	return ""
}

func request(t *testing.T, s *issue.Service, n issue.NewRequest) issue.Request {
	t.Helper()
	if n.Reason == "" {
		n.Reason = "Finance plan"
	}
	if n.RequestedBy == "" {
		n.RequestedBy = "finance_a"
	}
	r, err := s.Request(context.Background(), n)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// TestSponsorPurchaseNeedsASecondPerson: a sponsor purchase adds the account, moves nothing until a
// second person approves, is refused for its requester (service and CHECK), and moves once.
func TestSponsorPurchaseNeedsASecondPerson(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	s, sp := service(), sponsor()
	r := request(t, s, issue.NewRequest{Kind: issue.KindIssue, AccountID: sp, Amount: 1000, RequestedBy: "bd_a"})
	if r.LAKPaid != 12_000 || r.Status != issue.StatusPending || !r.CreatedAt.Equal(at) {
		t.Fatalf("request = %+v", r)
	}
	if _, err := s.Approve(ctx, r.ID, "bd_a"); code(err) != "SAME_APPROVER" {
		t.Fatalf("requester approval: %v", err)
	}
	_, err := owner.Exec(ctx, `UPDATE issue_log SET status = 'approved', decided_by = requested_by, decided_at = now() WHERE id = $1`, r.ID)
	if code(err) != "23514" {
		t.Fatalf("requester approval in SQL: %v", err)
	}
	if balance(t, sp) != 0 {
		t.Fatal("points moved before approval")
	}
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Go(func() { _, errs[i] = s.Approve(ctx, r.ID, "finance_a") })
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if got := balance(t, sp); got != 1000 {
		t.Fatalf("balance after 4 approvals = %d, want 1000", got)
	}
	got, err := s.Get(ctx, r.ID)
	if err != nil || got.Status != issue.StatusApproved || got.DecidedBy != "finance_a" || got.LAKPaid != 12_000 {
		t.Fatalf("stored = %+v %v", got, err)
	}
	var audits int
	if err := owner.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE subject_type = 'issue' AND subject_id = $1`, r.ID).Scan(&audits); err != nil || audits != 2 {
		t.Errorf("audit rows = %d %v", audits, err)
	}
	accts, err := s.Accounts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, a := range accts {
		if a.ID == sp && a.Kind == "sponsor" && a.Balance == 1000 || a.ID == "budget:reserve" {
			found++
		}
	}
	if found != 2 {
		t.Errorf("accounts = %+v", accts)
	}
}

// TestRefundNeverBelowZero: a refund larger than what the sponsor holds is refused and stays
// pending; the CHECK refuses a negative balance written by hand.
func TestRefundNeverBelowZero(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	s, sp := service(), sponsor()
	buy := request(t, s, issue.NewRequest{Kind: issue.KindIssue, AccountID: sp, Amount: 100})
	if _, err := s.Approve(ctx, buy.ID, "staff_b"); err != nil {
		t.Fatal(err)
	}
	big := request(t, s, issue.NewRequest{Kind: issue.KindRefund, AccountID: sp, Amount: 101})
	if _, err := s.Approve(ctx, big.ID, "staff_b"); code(err) != "INSUFFICIENT_BALANCE" {
		t.Fatalf("refund above balance: %v", err)
	}
	if balance(t, sp) != 100 {
		t.Fatal("a refused refund moved points")
	}
	exact := request(t, s, issue.NewRequest{Kind: issue.KindRefund, AccountID: sp, Amount: 100})
	got, err := s.Approve(ctx, exact.ID, "staff_b")
	if err != nil || got.Amount != -100 || got.LAKPaid != 1200 {
		t.Fatalf("refund: %+v %v", got, err)
	}
	if balance(t, sp) != 0 {
		t.Fatalf("balance = %d", balance(t, sp))
	}
	if _, err := owner.Exec(ctx, `UPDATE account_slices SET balance = -1 WHERE account_id = $1 AND slice = 0`, sp); code(err) != "23514" {
		t.Fatalf("negative balance: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO issue_log (kind, account_id, amount, lak_paid, reason, requested_by, created_at, status)
		VALUES ('refund', 'budget:content', -5, 0, 'not a sponsor', 'a', now(), 'pending')`); code(err) != "23514" {
		t.Fatalf("budget refund: %v", err)
	}
}

// TestReserveTopupsRaceToZero: two top-ups that each fit the reserve but not both: one moves, the
// other is refused, and the reserve ends exactly at what is left.
func TestReserveTopupsRaceToZero(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	s := service()
	start, habit, content := balance(t, "budget:reserve"), balance(t, "budget:habit"), balance(t, "budget:content")
	fill := request(t, s, issue.NewRequest{Kind: issue.KindIssue, AccountID: "budget:reserve", Amount: 100})
	if _, err := s.Approve(ctx, fill.ID, "staff_b"); err != nil {
		t.Fatal(err)
	}
	have := start + 100
	a := request(t, s, issue.NewRequest{Kind: issue.KindReserveTopup, AccountID: "budget:habit", Amount: have - 40})
	b := request(t, s, issue.NewRequest{Kind: issue.KindReserveTopup, AccountID: "budget:content", Amount: have - 40})
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, id := range []string{a.ID, b.ID} {
		wg.Go(func() { _, errs[i] = s.Approve(ctx, id, "staff_b") })
	}
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) || code(errors.Join(errs...)) != "INSUFFICIENT_BALANCE" {
		t.Fatalf("errs = %v", errs)
	}
	if got := balance(t, "budget:reserve"); got != 40 {
		t.Errorf("reserve = %d, want 40", got)
	}
	if moved := balance(t, "budget:habit") - habit + balance(t, "budget:content") - content; moved != have-40 {
		t.Errorf("budgets received %d, want %d", moved, have-40)
	}
	re := request(t, s, issue.NewRequest{Kind: issue.KindReclass, AccountID: "budget:reserve", FromAccount: "budget:games", Amount: 1})
	if _, err := s.Approve(ctx, re.ID, "staff_b"); code(err) != "INSUFFICIENT_BALANCE" {
		t.Errorf("reclass from an empty budget: %v", err)
	}
}

// TestIssueLogIsAppendOnly: no role deletes a row; a decided row and what was requested never change.
func TestIssueLogIsAppendOnly(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	s := service()
	r := request(t, s, issue.NewRequest{Kind: issue.KindIssue, AccountID: "budget:social", Amount: 5})
	if _, err := owner.Exec(ctx, `UPDATE issue_log SET amount = 500 WHERE id = $1`, r.ID); code(err) != "23001" {
		t.Errorf("change a pending amount: %v", err)
	}
	if _, err := s.Reject(ctx, r.ID, "staff_b", "not this month"); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`UPDATE issue_log SET status = 'pending', decided_by = NULL, decided_at = NULL WHERE id = $1`,
		`DELETE FROM issue_log WHERE id = $1`,
	} {
		if _, err := owner.Exec(ctx, q, r.ID); code(err) != "23001" {
			t.Errorf("%s as owner: %v", q, err)
		}
	}
	if _, err := pool.Exec(ctx, `DELETE FROM issue_log WHERE id = $1`, r.ID); code(err) != "42501" {
		t.Errorf("delete as points_admin: %v", err)
	}
	if _, err := owner.Exec(ctx, `TRUNCATE issue_log CASCADE`); code(err) != "23001" {
		t.Errorf("truncate: %v", err)
	}
}

func TestListAndExpireOnPostgres(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	s, sp := service(), sponsor()
	r := request(t, s, issue.NewRequest{Kind: issue.KindIssue, AccountID: sp, Amount: 7})
	list, err := s.List(ctx, issue.Filter{AccountID: sp})
	if err != nil || len(list) != 1 || list[0].ID != r.ID {
		t.Fatalf("list = %+v %v", list, err)
	}
	later := issue.NewService(pgrepo.New(pool), func() time.Time { return at.Add(issue.RequestTTL) })
	if _, err := later.Approve(ctx, r.ID, "staff_b"); code(err) != "ISSUE_EXPIRED" {
		t.Fatalf("approve stale: %v", err)
	}
	got, err := later.Get(ctx, r.ID)
	if err != nil || got.Status != issue.StatusExpired || got.DecidedBy != issue.SystemActor {
		t.Fatalf("stale = %+v %v", got, err)
	}
	pending := request(t, later, issue.NewRequest{Kind: issue.KindIssue, AccountID: sp, Amount: 3})
	muchLater := issue.NewService(pgrepo.New(pool), func() time.Time { return at.Add(3 * issue.RequestTTL) })
	if list, err := muchLater.List(ctx, issue.Filter{AccountID: sp, Status: issue.StatusExpired}); err != nil || len(list) != 2 {
		t.Fatalf("expired list = %+v %v", list, err)
	}
	if _, err := muchLater.Get(ctx, "not-a-uuid"); code(err) != "NOT_FOUND" {
		t.Errorf("bad id: %v", err)
	}
	if _, err := muchLater.Reject(ctx, pending.ID, "staff_b", "too late now"); code(err) != "ISSUE_EXPIRED" {
		t.Errorf("reject expired: %v", err)
	}
}

func slices(t *testing.T, account string) [16]int {
	t.Helper()
	var out [16]int
	rows, err := owner.Query(context.Background(), `SELECT slice, balance FROM account_slices WHERE account_id = $1`, account)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var s, b int
		if err := rows.Scan(&s, &b); err != nil {
			t.Fatal(err)
		}
		out[s] = b
	}
	return out
}

func mismatches(t *testing.T, account string) int {
	t.Helper()
	var n int
	if err := owner.QueryRow(context.Background(), `SELECT count(*) FROM v_account_mismatch WHERE account_id = $1`, account).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestApprovedMovesKeepTheSlicesEven: an approved issue spreads over the 16 slices, a refund takes
// the fullest first, and the slices always hold what the issue log says (v_account_mismatch).
func TestApprovedMovesKeepTheSlicesEven(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	s, sp := service(), sponsor()
	buy := request(t, s, issue.NewRequest{Kind: issue.KindIssue, AccountID: sp, Amount: 1000})
	if _, err := s.Approve(ctx, buy.ID, "staff_b"); err != nil {
		t.Fatal(err)
	}
	got := slices(t, sp)
	for i, b := range got {
		if want := 62 + map[bool]int{true: 1}[i < 8]; b != want {
			t.Fatalf("slices after 1000 = %v", got)
		}
	}
	refund := request(t, s, issue.NewRequest{Kind: issue.KindRefund, AccountID: sp, Amount: 8})
	if _, err := s.Approve(ctx, refund.ID, "staff_b"); err != nil {
		t.Fatal(err)
	}
	if got := slices(t, sp); got != [16]int{62, 62, 62, 62, 62, 62, 62, 62, 62, 62, 62, 62, 62, 62, 62, 62} {
		t.Errorf("slices after refunding 8 = %v, want 62 each (the fullest gave)", got)
	}
	if n := mismatches(t, sp); n != 0 {
		t.Errorf("account check: %d mismatches", n)
	}
}

// TestCampaignEndRefundsExactlyTheUnusedPoints: S_cola buys 1,000, users earn 40 through the
// campaign, ending it asks for a refund of exactly 960 (11,520 LAK) that only a second person can
// approve; after it the sponsor account is empty and no slice went below 0.
func TestCampaignEndRefundsExactlyTheUnusedPoints(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	s, sp := service(), sponsor()
	n := issue.NewCampaign{SponsorAccount: sp, Activity: "post", QuotaPerUserDay: 20, PointsPerAction: 10, StartsAt: at, EndsAt: at.Add(720 * time.Hour), CreatedBy: "bd_a"}
	if _, err := s.CreateCampaign(ctx, n); code(err) != "VALIDATION_ERROR" {
		t.Fatalf("campaign before the sponsor account exists: %v", err)
	}
	buy := request(t, s, issue.NewRequest{Kind: issue.KindIssue, AccountID: sp, Amount: 1000, RequestedBy: "bd_a"})
	if _, err := s.Approve(ctx, buy.ID, "finance_a"); err != nil {
		t.Fatal(err)
	}
	c, err := s.CreateCampaign(ctx, n)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateCampaign(ctx, n); code(err) != "CAMPAIGN_RUNNING" {
		t.Fatalf("second active campaign: %v", err)
	}
	// Stands for campaign earns: 40 points left two slices.
	if _, err := owner.Exec(ctx, `UPDATE account_slices SET balance = balance - 20 WHERE account_id = $1 AND slice IN (3, 9)`, sp); err != nil {
		t.Fatal(err)
	}
	end, err := s.EndCampaign(ctx, c.ID, "bd_a", "campaign over")
	if err != nil {
		t.Fatal(err)
	}
	if len(end.Refunds) != 1 {
		t.Fatalf("refunds = %+v", end.Refunds)
	}
	r := end.Refunds[0]
	if r.Amount != -960 || r.LAKPaid != 11_520 || r.Status != issue.StatusPending || len(end.Campaign.RefundIDs) != 1 ||
		end.Campaign.RefundIDs[0] != r.ID || end.Campaign.Status != issue.CampaignEnded || end.Campaign.EndedBy != "bd_a" {
		t.Fatalf("ended = %+v, refund %+v", end.Campaign, r)
	}
	if _, err := s.CreateCampaign(ctx, n); code(err) != "REFUND_PENDING" {
		t.Fatalf("new campaign while the refund is pending: %v", err)
	}
	if _, err := s.EndCampaign(ctx, c.ID, "bd_a", "campaign over"); code(err) != "CAMPAIGN_ENDED" {
		t.Errorf("end twice: %v", err)
	}
	if _, err := s.Approve(ctx, r.ID, "bd_a"); code(err) != "SAME_APPROVER" {
		t.Fatalf("refund approved by who ended the campaign: %v", err)
	}
	if balance(t, sp) != 960 {
		t.Fatal("points left before the refund was approved")
	}
	if _, err := s.Approve(ctx, r.ID, "finance_a"); err != nil {
		t.Fatal(err)
	}
	if got := slices(t, sp); got != [16]int{} {
		t.Errorf("slices after the refund = %v, want all 0", got)
	}
	list, err := s.Campaigns(ctx, issue.CampaignEnded)
	found := false
	for _, x := range list {
		found = found || x.ID == c.ID && len(x.RefundIDs) == 1 && x.RefundIDs[0] == r.ID
	}
	if err != nil || !found {
		t.Errorf("ended campaigns = %+v %v", list, err)
	}
	var audits int
	if err := owner.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE subject_type = 'campaign' AND subject_id = $1`, c.ID).Scan(&audits); err != nil || audits != 2 {
		t.Errorf("campaign audit rows = %d %v", audits, err)
	}
	// A new campaign on the emptied account ends with nothing to refund.
	c2, err := s.CreateCampaign(ctx, n)
	if err != nil {
		t.Fatal(err)
	}
	if end, err := s.EndCampaign(ctx, c2.ID, "bd_a", "nothing left"); err != nil || len(end.Refunds) != 0 {
		t.Errorf("empty end: %+v %v", end, err)
	}
}

// TestRefundOfAnUnknownSponsorOnPostgres: the FK refuses it as 422 and no account row appears.
func TestRefundOfAnUnknownSponsorOnPostgres(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	sp := sponsor()
	_, err := service().Request(ctx, issue.NewRequest{Kind: issue.KindRefund, AccountID: sp, Amount: 5, Reason: "refund unused", RequestedBy: "finance_a"})
	if code(err) != "VALIDATION_ERROR" {
		t.Fatalf("refund of an unknown sponsor: %v", err)
	}
	var n int
	if err := owner.QueryRow(ctx, `SELECT count(*) FROM point_accounts WHERE id = $1`, sp).Scan(&n); err != nil || n != 0 {
		t.Fatalf("account rows = %d %v", n, err)
	}
	// The LAK of a sponsor row is the points times 12, never another number.
	buy := request(t, service(), issue.NewRequest{Kind: issue.KindIssue, AccountID: sp, Amount: 10})
	_, err = pool.Exec(ctx, `INSERT INTO issue_log (kind, account_id, amount, lak_paid, reason, requested_by, created_at, status)
		VALUES ('refund', $1, -10, 100, 'wrong price', 'a', now(), 'pending')`, buy.AccountID)
	if code(err) != "23514" {
		t.Fatalf("wrong refund lak_paid: %v", err)
	}
}

// TestCampaignEndAboveTheCapOnPostgres: 20,000,001 unused points end the campaign as refunds of
// 10,000,000 + 10,000,000 + 1, all linked to it; approved, they empty the account exactly.
func TestCampaignEndAboveTheCapOnPostgres(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	s, sp := service(), sponsor()
	for _, points := range []int{issue.MaxAmount, issue.MaxAmount, 1} {
		buy := request(t, s, issue.NewRequest{Kind: issue.KindIssue, AccountID: sp, Amount: points, RequestedBy: "bd_a"})
		if _, err := s.Approve(ctx, buy.ID, "finance_a"); err != nil {
			t.Fatal(err)
		}
	}
	c, err := s.CreateCampaign(ctx, issue.NewCampaign{SponsorAccount: sp, Activity: "post", QuotaPerUserDay: 20, PointsPerAction: 10, StartsAt: at, EndsAt: at.Add(time.Hour), CreatedBy: "bd_a"})
	if err != nil {
		t.Fatal(err)
	}
	end, err := s.EndCampaign(ctx, c.ID, "bd_a", "campaign over")
	if err != nil || len(end.Refunds) != 3 {
		t.Fatalf("end: %+v %v", end.Refunds, err)
	}
	for _, r := range end.Refunds {
		if _, err := s.Approve(ctx, r.ID, "finance_a"); err != nil {
			t.Fatal(err)
		}
	}
	if b := balance(t, sp); b != 0 {
		t.Errorf("balance after the refunds = %d", b)
	}
	var linked int
	if err := owner.QueryRow(ctx, `SELECT count(*) FROM campaign_refunds WHERE campaign_id = $1`, c.ID).Scan(&linked); err != nil || linked != 3 {
		t.Errorf("linked refunds = %d %v", linked, err)
	}
	if n := mismatches(t, sp); n != 0 {
		t.Errorf("account check: %d mismatches", n)
	}
}

// TestCampaignSummaryOnPostgres: GET /campaigns/{id} counts the decisions (as points_admin): points
// and users paid, refused actions per outcome, and what the sponsor account holds.
func TestCampaignSummaryOnPostgres(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	s, sp := service(), sponsor()
	buy := request(t, s, issue.NewRequest{Kind: issue.KindIssue, AccountID: sp, Amount: 1000, RequestedBy: "bd_a"})
	if _, err := s.Approve(ctx, buy.ID, "finance_a"); err != nil {
		t.Fatal(err)
	}
	c, err := s.CreateCampaign(ctx, issue.NewCampaign{SponsorAccount: sp, Activity: "kiosk_checkin", QuotaPerUserDay: 20,
		PointsPerAction: 10, StartsAt: at, EndsAt: at.Add(time.Hour), CreatedBy: "bd_a"})
	if err != nil {
		t.Fatal(err)
	}
	empty, err := s.Campaign(ctx, c.ID)
	if err != nil || empty.PointsPerAction != 10 || empty.SponsorBalance != 1000 || empty.Summary.PaidPoints != 0 || len(empty.Summary.Refused) != 0 {
		t.Fatalf("new campaign view = %+v %v", empty, err)
	}
	for i, u := range []string{"u1", "u1", "u2"} {
		key := fmt.Sprintf("campaign:%s-%d:earn:%s:1", c.ID, i, u)
		if _, err := owner.Exec(ctx, `WITH e AS (INSERT INTO point_entries (user_id, type, category, amount, rule_key, action_day, funded_by, reason, source_type, source_id, created_at)
			VALUES ($1, 'earn', 'play', 10, $2, '2026-12-08', $3, 'Sponsor campaign', 'campaign', $4, now()) RETURNING id)
			INSERT INTO campaign_decisions (user_id, activity_id, campaign_id, lao_day, outcome, amount, entry_id, slice, event_id)
			SELECT $1, $4, $5, '2026-12-08', 'awarded', 10, id, 0, 'e' FROM e`, u, key, sp, fmt.Sprint(c.ID, "-", i), c.ID); err != nil {
			t.Fatal(err)
		}
	}
	for i, outcome := range []string{"daily_quota_reached", "daily_quota_reached", "paused"} {
		if _, err := owner.Exec(ctx, `INSERT INTO campaign_decisions (user_id, activity_id, campaign_id, lao_day, outcome, amount, event_id)
			VALUES ('u3', $1, $2, '2026-12-08', $3, 0, 'e')`, fmt.Sprint(c.ID, "-r", i), c.ID, outcome); err != nil {
			t.Fatal(err)
		}
	}
	v, err := s.Campaign(ctx, c.ID)
	if err != nil || v.Summary.PaidPoints != 30 || v.Summary.PaidUsers != 2 || v.Summary.Refused["daily_quota_reached"] != 2 ||
		v.Summary.Refused["paused"] != 1 || len(v.Summary.Refused) != 2 {
		t.Errorf("summary = %+v %v", v.Summary, err)
	}
	if _, err := s.Campaign(ctx, "00000000-0000-4000-8000-000000000000"); code(err) != "NOT_FOUND" {
		t.Errorf("unknown campaign: %v", err)
	}
}

// TestAccountSlicesOnPostgres: the account page's slices sum to its balance, an unknown account is
// not found, and the campaign page lists the refund its end asked for (read as points_admin).
func TestAccountSlicesOnPostgres(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	s, sp := service(), sponsor()
	if _, err := s.Account(ctx, sp); code(err) != "NOT_FOUND" {
		t.Fatalf("before the purchase: %v", err)
	}
	buy := request(t, s, issue.NewRequest{Kind: issue.KindIssue, AccountID: sp, Amount: 1000})
	if _, err := s.Approve(ctx, buy.ID, "staff_b"); err != nil {
		t.Fatal(err)
	}
	a, err := s.Account(ctx, sp)
	if err != nil || a.Balance != 1000 || a.Kind != "sponsor" || len(a.Slices) != 16 {
		t.Fatalf("account = %+v %v", a, err)
	}
	var sum int64
	for _, b := range a.Slices {
		sum += b
	}
	if sum != a.Balance {
		t.Errorf("slices sum %d, balance %d", sum, a.Balance)
	}
	c, err := s.CreateCampaign(ctx, issue.NewCampaign{SponsorAccount: sp, Activity: "post", QuotaPerUserDay: 20, PointsPerAction: 10, StartsAt: at, EndsAt: at.Add(time.Hour), CreatedBy: "bd_a"})
	if err != nil {
		t.Fatal(err)
	}
	end, err := s.EndCampaign(ctx, c.ID, "bd_a", "campaign over")
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Campaign(ctx, c.ID)
	if err != nil || got.SponsorBalance != 1000 || len(got.Refunds) != 1 || got.Refunds[0].ID != end.Refunds[0].ID ||
		len(got.RefundIDs) != 1 || got.Status != issue.CampaignEnded {
		t.Fatalf("campaign = %+v %v", got, err)
	}
	if _, err := s.Campaign(ctx, "not-a-uuid"); code(err) != "NOT_FOUND" {
		t.Errorf("malformed id: %v", err)
	}
}

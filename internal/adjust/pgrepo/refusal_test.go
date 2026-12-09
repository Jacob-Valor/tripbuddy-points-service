package pgrepo_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/adjust"
	"github.com/paperplanehq/tripbuddy-points-service/internal/adjust/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	ledgerpg "github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/testpg"
)

// Manual refusal refunds on Postgres (intent 0056), as points_admin: the voucher is issued by the
// app's path (schema owner pool), the refund is requested and approved through adjust.Refusals.

// openVoucher gives a new user 600 spendable points and issues them one 500-point voucher.
func openVoucher(t *testing.T) ledger.Voucher {
	t.Helper()
	ctx := context.Background()
	n := seq.Add(1)
	u, vendor, reward := user(), fmt.Sprintf("v-rf-%d", n), fmt.Sprintf("r-rf-%d-%d", time.Now().UnixNano(), n)
	if _, err := owner.Exec(ctx, `INSERT INTO reward_snapshots (reward_id, vendor_id, cost_points, face_value_lak,
		tripbuddy_share_lak, funded_by, min_bill_lak, min_age, version, updated_at)
		VALUES ($1, $2, 500, 5000, 5000, 'tripbuddy', 15000, 13, 1, now())`, reward, vendor); err != nil {
		t.Fatal(err)
	}
	repo := ledgerpg.New(owner)
	svc := ledger.NewService(repo, nil, earn.Default, nil)
	err := repo.InVoucherTx(ctx, func(tx ledger.VoucherTx) error {
		_, err := svc.PostEntry(ctx, tx, ledger.NewEntry{UserID: u, Type: ledger.TypeAdmin, Category: ledger.CategoryAdmin,
			Amount: 600, RuleKey: u + ":credit", FundedBy: ledger.FundedTripbuddy, Reason: "Test credit",
			SourceType: ledger.SourceAdjustment, SourceID: "test"})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var req string
	if err := owner.QueryRow(ctx, `SELECT gen_random_uuid()::text`).Scan(&req); err != nil {
		t.Fatal(err)
	}
	res, err := ledger.NewVouchers(svc, repo, allOn{}, ledger.DefaultVoucherSettings, nil, nil).Issue(ctx,
		ledger.IssueRequest{UserID: u, RequestID: req, RewardID: reward})
	if err != nil {
		t.Fatal(err)
	}
	return res.Voucher
}

// allOn is a Switches with every switch on: Issue asks redeem.issue (00062) before it spends.
type allOn struct{}

func (allOn) Off(context.Context, ...string) ([]string, error) { return nil, nil }

func code(err error) string {
	if e, ok := apperr.As(err); ok {
		return e.Code
	}
	return fmt.Sprint(err)
}

func refusalsAt(clock *time.Time) *adjust.Refusals {
	now := func() time.Time { return *clock }
	return adjust.NewRefusals(pgrepo.New(pool, ledger.NewService(ledgerpg.New(pool), nil, earn.Default, now)), now)
}

func wantStatus(t *testing.T, v ledger.Voucher, status string) {
	t.Helper()
	if n := count(t, `SELECT count(*) FROM vouchers WHERE id = $1 AND status = $2`, v.ID, status); n != 1 {
		t.Errorf("voucher %d is not %s", v.ID, status)
	}
}

func TestRefusalRefundOnPostgres(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	v := openVoucher(t)
	clock := time.Now().UTC()
	s := refusalsAt(&clock)
	r, err := s.Request(ctx, adjust.NewRefusal{VoucherID: v.ID, Reason: "Shop refused the voucher, ticket 12", RequestedBy: "staff-a"})
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != adjust.StatusPending || r.UserID != v.UserID || r.CostPoints != 500 {
		t.Fatalf("request = %+v", r)
	}
	wantStatus(t, v, ledger.VoucherIssued)
	if _, err := s.Request(ctx, adjust.NewRefusal{VoucherID: v.ID, Reason: "asked twice", RequestedBy: "staff-c"}); code(err) != ledger.CodeRefundRequested {
		t.Errorf("second request = %v", err)
	}
	if _, err := s.Approve(ctx, r.ID, "staff-a", ""); code(err) != "SAME_APPROVER" {
		t.Errorf("self approve = %v", err)
	}
	got, err := s.Approve(ctx, r.ID, "staff-b", "")
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != adjust.StatusApproved || got.RefundEntryID == nil || got.DecidedBy != "staff-b" {
		t.Fatalf("approved = %+v", got)
	}
	wantStatus(t, v, ledger.VoucherRefused)
	key := ledger.VoucherRuleKey(v.ID, ledger.TypeRefund, v.UserID)
	if n := count(t, `SELECT count(*) FROM point_entries WHERE rule_key = $1 AND id = $2 AND type = 'refund' AND amount = 500
		AND spendable_after IS NULL`, key, *got.RefundEntryID); n != 1 {
		t.Errorf("refund entries = %d", n)
	}
	if n := count(t, `SELECT balance FROM wallets WHERE user_id = $1`, v.UserID); n != 600 {
		t.Errorf("balance = %d", n)
	}
	if n := count(t, `SELECT count(*) FROM v_wallet_ledger_mismatch WHERE user_id = $1`, v.UserID); n != 0 {
		t.Error("wallet and ledger disagree")
	}
	// Retried approval: the same answer, still one refund.
	again, err := s.Approve(ctx, r.ID, "staff-c", "")
	if err != nil || again.DecidedBy != "staff-b" {
		t.Errorf("retry = %+v, %v", again, err)
	}
	if n := count(t, `SELECT count(*) FROM point_entries WHERE user_id = $1 AND type = 'refund'`, v.UserID); n != 1 {
		t.Errorf("refunds = %d", n)
	}
	if n := count(t, `SELECT count(*) FROM audit_log WHERE subject_type = 'voucher_refusal' AND subject_id = $1`, r.ID); n != 2 {
		t.Errorf("audit rows = %d", n)
	}
	if _, err := s.Request(ctx, adjust.NewRefusal{VoucherID: v.ID, Reason: "and again later", RequestedBy: "staff-c"}); code(err) != ledger.CodeVoucherClosed {
		t.Errorf("request after refund = %v", err)
	}
	list, err := s.List(ctx, adjust.RefusalFilter{VoucherID: v.ID})
	if err != nil || len(list) != 1 || list[0].ID != r.ID {
		t.Errorf("list = %+v, %v", list, err)
	}
	if got, err := s.Get(ctx, r.ID); err != nil || got.RefundEntryID == nil {
		t.Errorf("get = %+v, %v", got, err)
	}
	if _, err := s.Get(ctx, "not-a-uuid"); code(err) != "NOT_FOUND" {
		t.Errorf("get bad id = %v", err)
	}
}

// TestRefusalOwnVoucherOnPostgres: a staff member whose subject or app account owns the voucher
// cannot approve its refund; nothing moves until someone else does.
func TestRefusalOwnVoucherOnPostgres(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	v := openVoucher(t)
	clock := time.Now().UTC()
	s := refusalsAt(&clock)
	r, err := s.Request(ctx, adjust.NewRefusal{VoucherID: v.ID, Reason: "Shop refused the voucher, ticket 13", RequestedBy: "staff-a"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Approve(ctx, r.ID, v.UserID, ""); code(err) != "SELF_ADJUSTMENT" {
		t.Errorf("owner approve = %v", err)
	}
	if _, err := s.Approve(ctx, r.ID, "staff-b", v.UserID); code(err) != "SELF_ADJUSTMENT" {
		t.Errorf("owner approve by app_sub = %v", err)
	}
	wantStatus(t, v, ledger.VoucherIssued)
	if n := count(t, `SELECT count(*) FROM point_entries WHERE user_id = $1 AND type = 'refund'`, v.UserID); n != 0 {
		t.Errorf("refunds = %d", n)
	}
	if n := count(t, `SELECT count(*) FROM voucher_refusal_requests WHERE id = $1 AND status = 'pending'`, r.ID); n != 1 {
		t.Error("request is no longer pending")
	}
	if got, err := s.Approve(ctx, r.ID, "staff-b", "u-other"); err != nil || got.Status != adjust.StatusApproved {
		t.Fatalf("approve by someone else = %+v, %v", got, err)
	}
	wantStatus(t, v, ledger.VoucherRefused)
}

// TestRefusalSecondPersonInDatabase: the CHECK refuses an approval by the requester even when the
// service is bypassed.
func TestRefusalSecondPersonInDatabase(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	v := openVoucher(t)
	clock := time.Now().UTC()
	r, err := refusalsAt(&clock).Request(ctx, adjust.NewRefusal{VoucherID: v.ID, Reason: "shop refused it", RequestedBy: "staff-a"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `UPDATE voucher_refusal_requests SET status = 'approved', decided_by = 'staff-a', decided_at = now() WHERE id = $1`, r.ID)
	if pgCode(err) != "23514" {
		t.Errorf("self approval in SQL: %v", err)
	}
	_, err = pool.Exec(ctx, `UPDATE voucher_refusal_requests SET status = 'withdrawn', decided_by = 'staff-b', decided_at = now() WHERE id = $1`, r.ID)
	if pgCode(err) != "23514" {
		t.Errorf("withdrawal by another person: %v", err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM voucher_refusal_requests WHERE id = $1`, r.ID); pgCode(err) != "42501" {
		t.Errorf("delete as points_admin: %v", err)
	}
}

func TestRefusalExpiresOnPostgres(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	v := openVoucher(t)
	clock := time.Now().UTC()
	s := refusalsAt(&clock)
	r, err := s.Request(ctx, adjust.NewRefusal{VoucherID: v.ID, Reason: "shop refused it", RequestedBy: "staff-a"})
	if err != nil {
		t.Fatal(err)
	}
	clock = clock.Add(adjust.RequestTTL)
	if _, err := s.Approve(ctx, r.ID, "staff-b", ""); code(err) != "ADJUSTMENT_EXPIRED" {
		t.Fatalf("approve after 72 h = %v", err)
	}
	if n := count(t, `SELECT count(*) FROM voucher_refusal_requests WHERE id = $1 AND status = 'expired' AND decided_by = 'system'
		AND decided_at = requested_at + interval '72 hours'`, r.ID); n != 1 {
		t.Error("request not stored as expired")
	}
	wantStatus(t, v, ledger.VoucherIssued)
	if n := count(t, `SELECT count(*) FROM point_entries WHERE user_id = $1 AND type = 'refund'`, v.UserID); n != 0 {
		t.Errorf("refunds = %d", n)
	}
	// Expired frees the voucher: a new request may be made, and List expires stale ones too.
	r2, err := s.Request(ctx, adjust.NewRefusal{VoucherID: v.ID, Reason: "asked again", RequestedBy: "staff-a"})
	if err != nil {
		t.Fatal(err)
	}
	clock = clock.Add(adjust.RequestTTL)
	if _, err := s.List(ctx, adjust.RefusalFilter{Status: adjust.StatusPending}); err != nil {
		t.Fatal(err)
	}
	if n := count(t, `SELECT count(*) FROM voucher_refusal_requests WHERE id = $1 AND status = 'expired'`, r2.ID); n != 1 {
		t.Error("list did not expire the stale request")
	}
	if n := count(t, `SELECT count(*) FROM audit_log WHERE subject_id = $1 AND action = 'voucher_refund.expired' AND actor = 'system'`, r2.ID); n != 1 {
		t.Errorf("expiry audit rows = %d", n)
	}
}

// TestRefusalAfterVoucherClosed: the voucher was cancelled after the request; approval is refused
// and rolls back, rejection still works.
func TestRefusalAfterVoucherClosed(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	v := openVoucher(t)
	clock := time.Now().UTC()
	s := refusalsAt(&clock)
	r, err := s.Request(ctx, adjust.NewRefusal{VoucherID: v.ID, Reason: "shop refused it", RequestedBy: "staff-a"})
	if err != nil {
		t.Fatal(err)
	}
	repo := ledgerpg.New(owner)
	if _, err := ledger.NewVouchers(ledger.NewService(repo, nil, earn.Default, nil), repo, allOn{}, ledger.DefaultVoucherSettings, nil, nil).
		Cancel(ctx, v.UserID, v.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Approve(ctx, r.ID, "staff-b", ""); code(err) != ledger.CodeVoucherClosed {
		t.Fatalf("approve = %v", err)
	}
	if n := count(t, `SELECT count(*) FROM voucher_refusal_requests WHERE id = $1 AND status = 'pending'`, r.ID); n != 1 {
		t.Error("request changed by a refused approval")
	}
	if n := count(t, `SELECT count(*) FROM point_entries WHERE user_id = $1 AND type = 'refund'`, v.UserID); n != 1 {
		t.Errorf("refunds = %d, want only the cancel's", n)
	}
	got, err := s.Reject(ctx, r.ID, "staff-b", "voucher was cancelled by the user")
	if err != nil || got.Status != adjust.StatusRejected {
		t.Errorf("reject = %+v, %v", got, err)
	}
	if _, err := s.Request(ctx, adjust.NewRefusal{VoucherID: 999_999_999, Reason: "unknown voucher", RequestedBy: "staff-a"}); code(err) != ledger.CodeVoucherNotFound {
		t.Errorf("unknown voucher = %v", err)
	}
}

// TestConcurrentRefusalApprovalsRefundOnce: eight approvers at once give one refund.
func TestConcurrentRefusalApprovalsRefundOnce(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	v := openVoucher(t)
	clock := time.Now().UTC()
	s := refusalsAt(&clock)
	r, err := s.Request(ctx, adjust.NewRefusal{VoucherID: v.ID, Reason: "shop refused it", RequestedBy: "staff-a"})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := range 8 {
		wg.Go(func() {
			_, err := s.Approve(ctx, r.ID, fmt.Sprintf("staff-%d", i+2), "")
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("approve: %v", err)
		}
	}
	if n := count(t, `SELECT count(*) FROM point_entries WHERE user_id = $1 AND type = 'refund'`, v.UserID); n != 1 {
		t.Errorf("refunds = %d, want 1", n)
	}
}

// TestRefusalRefundInShadow: with ledger.funder_shadow on, the approved refund (points_admin)
// moves funder accounts in its transaction and the end accounts still match their moves.
func TestRefusalRefundInShadow(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	set := func(off bool) error {
		_, err := owner.Exec(ctx, `UPDATE kill_switches SET off = $1 WHERE key = 'ledger.funder_shadow'`, off)
		return err
	}
	if _, err := owner.Exec(ctx, `DELETE FROM funder_accounts`); err != nil {
		t.Fatal(err)
	}
	if err := set(false); err != nil {
		t.Fatal(err)
	}
	// Leave the switch and funder_accounts as found: 00022 refuses the switch on while rows remain,
	// and the adjustment shadow tests after this file expect a clean start.
	t.Cleanup(func() {
		if err := set(true); err != nil {
			t.Error(err)
		}
		if _, err := owner.Exec(ctx, `DELETE FROM funder_accounts`); err != nil {
			t.Error(err)
		}
	})
	v := openVoucher(t)
	clock := time.Now().UTC()
	s := refusalsAt(&clock)
	r, err := s.Request(ctx, adjust.NewRefusal{VoucherID: v.ID, Reason: "shop refused it", RequestedBy: "staff-a"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Approve(ctx, r.ID, "staff-b", "")
	if err != nil {
		t.Fatal(err)
	}
	if n := count(t, `SELECT count(*) FROM entry_moves WHERE entry_id = $1`, *got.RefundEntryID); n == 0 {
		t.Error("the refund moved no funder accounts")
	}
	if n := count(t, `SELECT count(*) FROM v_end_account_mismatch`); n != 0 {
		t.Errorf("%d end accounts disagree with their moves", n)
	}
}

// TestRefusalPaysDownWriteOff: an open fraud write-off takes the refund first (points_admin
// appends the recovery); nothing is left for a refund entry.
func TestRefusalPaysDownWriteOff(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	v := openVoucher(t)
	if _, err := owner.Exec(ctx, `INSERT INTO fraud_write_offs (user_id, source, amount, reason) VALUES ($1, 'test', 800, 'test')`, v.UserID); err != nil {
		t.Fatal(err)
	}
	clock := time.Now().UTC()
	s := refusalsAt(&clock)
	r, err := s.Request(ctx, adjust.NewRefusal{VoucherID: v.ID, Reason: "shop refused it", RequestedBy: "staff-a"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Approve(ctx, r.ID, "staff-b", "")
	if err != nil {
		t.Fatal(err)
	}
	if got.RefundEntryID != nil {
		t.Errorf("refund entry = %v, want none", *got.RefundEntryID)
	}
	wantStatus(t, v, ledger.VoucherRefused)
	if n := count(t, `SELECT amount FROM write_off_recoveries WHERE source = $1`, ledger.VoucherRuleKey(v.ID, ledger.TypeRefund, v.UserID)); n != 500 {
		t.Errorf("recovered %d", n)
	}
}

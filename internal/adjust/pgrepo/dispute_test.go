package pgrepo_test

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/adjust"
	"github.com/paperplanehq/tripbuddy-points-service/internal/creatorcash"
	creatorcashpg "github.com/paperplanehq/tripbuddy-points-service/internal/creatorcash/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/testpg"
)

func errCode(err error) string {
	if e, ok := apperr.As(err); ok {
		return e.Code
	}
	if err == nil {
		return ""
	}
	return err.Error()
}

func dispute(u string) adjust.NewDispute {
	return adjust.NewDispute{UserID: u, PeriodMonth: "2026-10", Channel: "messenger", ReceivedAt: "2026-11-18T09:00:00+07:00",
		Summary: "views of 3 October are missing", ClaimedLAK: new(int64(250_000)), OpenedBy: "staff-a"}
}

func correction(u, disputeID string, amount int) adjust.NewRequest {
	return adjust.NewRequest{UserID: u, Amount: amount, Reason: "recounted views of 3 October", RequestedBy: "staff-a",
		Target: adjust.TargetCreatorCash, CreatorKind: adjust.CashAdjustment, DisputeID: disputeID}
}

// TestDisputeCorrectionOnPostgres (req. 2-10): a dispute is recorded, answered and corrected by a
// second person as points_admin; the creators row, the creator_earnings row, the decision, the
// dispute and the audit rows commit together; a retry writes nothing; the reconcile view is clean.
func TestDisputeCorrectionOnPostgres(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	u := user()
	svc := services()

	d, err := svc.OpenDispute(ctx, dispute(u))
	if err != nil || d.Status != adjust.DisputeOpen || d.ID == "" || *d.ClaimedLAK != 250_000 {
		t.Fatalf("open = %+v %v", d, err)
	}
	if _, err := svc.OpenDispute(ctx, dispute(u)); errCode(err) != "DISPUTE_OPEN" {
		t.Errorf("second open dispute: %v", err)
	}
	if a, err := svc.AnswerDispute(ctx, d.ID, "staff-a"); err != nil || a.AnsweredBy != "staff-a" || a.FirstAnswerAt == nil {
		t.Fatalf("answer = %+v %v", a, err)
	}
	if a, err := svc.AnswerDispute(ctx, d.ID, "staff-b"); err != nil || a.AnsweredBy != "staff-a" {
		t.Errorf("second answer = %+v %v", a, err)
	}

	r, err := svc.Request(ctx, correction(u, d.ID, 120_000))
	if err != nil || r.Status != adjust.StatusPending || !r.NeedsApproval || r.Target != adjust.TargetCreatorCash || r.DisputeID != d.ID {
		t.Fatalf("correction = %+v %v", r, err)
	}
	if _, err := svc.Request(ctx, correction(u, d.ID, 1)); errCode(err) != "CORRECTION_PENDING" {
		t.Errorf("second correction: %v", err)
	}
	if _, err := svc.NoChange(ctx, d.ID, "staff-a", "the statement is right"); errCode(err) != "CORRECTION_PENDING" {
		t.Errorf("no change while pending: %v", err)
	}
	// Creator cash never counts towards the points threshold: a 500-point wallet request by the same
	// requester for the same user still applies at once.
	w, err := svc.Request(ctx, adjust.NewRequest{UserID: u, Amount: 500, Reason: "event prize", RequestedBy: "staff-a"})
	if err != nil || w.Status != adjust.StatusApproved || w.Target != adjust.TargetWallet {
		t.Errorf("wallet request after creator cash = %+v %v", w, err)
	}
	if _, err := svc.Approve(ctx, r.ID, "staff-a", ""); errCode(err) != "SAME_APPROVER" {
		t.Errorf("requester approved: %v", err)
	}
	if _, err := svc.Approve(ctx, r.ID, u, ""); errCode(err) != "SELF_ADJUSTMENT" {
		t.Errorf("creator approved: %v", err)
	}
	if n := count(t, `SELECT count(*) FROM creator_earnings WHERE user_id = $1`, u); n != 0 {
		t.Fatalf("refused approvals wrote %d rows", n)
	}

	got, err := svc.Approve(ctx, r.ID, "staff-b", "")
	if err != nil || got.Status != adjust.StatusApproved || got.CreatorEntryID == nil || got.EntryID != nil {
		t.Fatalf("approved = %+v %v", got, err)
	}
	if n := count(t, `SELECT count(*) FROM creator_earnings WHERE id = $1 AND user_id = $2 AND kind = 'adjustment' AND amount_lak = 120000
		AND idempotency_key = $3 AND approval_id = $4 AND created_by = 'staff-b' AND reason = 'recounted views of 3 October'`,
		*got.CreatorEntryID, u, "adjustment:"+r.ID, r.ID); n != 1 {
		t.Errorf("creator_earnings row not in the expected shape")
	}
	if n := count(t, `SELECT count(*) FROM creators WHERE user_id = $1`, u); n != 1 {
		t.Errorf("creators row = %d", n)
	}
	if n := count(t, `SELECT count(*) FROM v_creator_cash_unapproved WHERE user_id = $1`, u); n != 0 {
		t.Errorf("reconcile view flags the approved row")
	}
	if again, err := svc.Approve(ctx, r.ID, "staff-b", ""); err != nil || *again.CreatorEntryID != *got.CreatorEntryID {
		t.Errorf("retry = %+v %v", again, err)
	}
	if n := count(t, `SELECT count(*) FROM creator_earnings WHERE user_id = $1`, u); n != 1 {
		t.Errorf("rows after retry = %d", n)
	}

	det, err := svc.DisputeDetail(ctx, d.ID)
	if err != nil || det.Status != adjust.DisputeCorrected || det.ResolvedBy != "staff-b" || det.PayBy == nil || det.Request == nil ||
		det.Request.ID != r.ID || det.Statement.CorrectionsLAK != 120_000 || det.Statement.OwedLAK != 120_000 || det.Statement.MonthCloseLAK != nil {
		t.Fatalf("detail = %+v %v", det, err)
	}
	if want := time.Date(2026, 11, 26, 11, 0, 0, 0, time.UTC); !det.PayBy.Equal(want) {
		t.Errorf("pay_by = %v, want %v", det.PayBy, want)
	}
	var actions []string
	for _, a := range det.Audit {
		actions = append(actions, a.Action)
	}
	if got := strings.Join(actions, ","); got != "creator_dispute.opened,creator_dispute.answered,creator_dispute.corrected" {
		t.Errorf("trail = %s", got)
	}
	if _, err := svc.AnswerDispute(ctx, d.ID, "staff-a"); errCode(err) != "DISPUTE_CLOSED" {
		t.Errorf("answer after correction: %v", err)
	}

	list, err := svc.Disputes(ctx, adjust.DisputeFilter{UserID: u, Status: adjust.DisputeCorrected, PeriodMonth: "2026-10"})
	if err != nil || len(list) != 1 || list[0].RequestStatus != adjust.StatusApproved {
		t.Errorf("list = %+v %v", list, err)
	}
	cash, err := svc.List(ctx, adjust.Filter{UserID: u, Target: adjust.TargetCreatorCash})
	if err != nil || len(cash) != 1 || cash[0].DisputeID != d.ID || cash[0].CreatorKind != adjust.CashAdjustment {
		t.Errorf("creator cash list = %+v %v", cash, err)
	}
	if _, err := svc.DisputeDetail(ctx, "not-a-uuid"); errCode(err) != "NOT_FOUND" {
		t.Errorf("bad id: %v", err)
	}
}

// TestDisputeAfterWithdrawAndExpiryOnPostgres (req. 11): a withdrawn or expired correction leaves the
// dispute open for a new decision, and the dispute shows the request's status.
func TestDisputeAfterWithdrawAndExpiryOnPostgres(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	u := user()
	svc := services()
	d, err := svc.OpenDispute(ctx, dispute(u))
	if err != nil {
		t.Fatal(err)
	}
	r, err := svc.Request(ctx, correction(u, d.ID, -40_000))
	if err != nil {
		t.Fatal(err)
	}
	if w, err := svc.Reject(ctx, r.ID, "staff-a", "wrong amount typed"); err != nil || w.Status != adjust.StatusWithdrawn {
		t.Fatalf("withdraw = %+v %v", w, err)
	}
	r2, err := svc.Request(ctx, correction(u, d.ID, -30_000))
	if err != nil {
		t.Fatalf("new correction after withdraw: %v", err)
	}
	later := servicesAt(adjust.RequestTTL + time.Minute)
	list, err := later.Disputes(ctx, adjust.DisputeFilter{UserID: u})
	if err != nil || len(list) != 1 || list[0].Status != adjust.DisputeOpen || list[0].RequestStatus != adjust.StatusExpired || list[0].RequestID != r2.ID {
		t.Fatalf("after expiry = %+v %v", list, err)
	}
	closed, err := later.NoChange(ctx, d.ID, "staff-b", "the statement was right")
	if err != nil || closed.Status != adjust.DisputeNoChange || closed.ResolvedBy != "staff-b" || closed.PayBy != nil {
		t.Fatalf("no change = %+v %v", closed, err)
	}
	if n := count(t, `SELECT count(*) FROM creator_earnings WHERE user_id = $1`, u); n != 0 {
		t.Errorf("rows = %d", n)
	}
	if _, err := later.Request(ctx, correction(u, d.ID, -30_000)); errCode(err) != "DISPUTE_CLOSED" {
		t.Errorf("correction on a closed dispute: %v", err)
	}
	if _, err := svc.OpenDispute(ctx, dispute(u)); err != nil {
		t.Errorf("new dispute after the closed one: %v", err)
	}
}

// TestAnswerShowsExpiredRequestOnPostgres (req. 11): answering expires stale requests first, so the
// answered dispute never shows a request older than 72 h as pending.
func TestAnswerShowsExpiredRequestOnPostgres(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	u := user()
	svc := services()
	d, err := svc.OpenDispute(ctx, dispute(u))
	if err != nil {
		t.Fatal(err)
	}
	r, err := svc.Request(ctx, correction(u, d.ID, -40_000))
	if err != nil {
		t.Fatal(err)
	}
	a, err := servicesAt(adjust.RequestTTL+time.Minute).AnswerDispute(ctx, d.ID, "staff-a")
	if err != nil || a.RequestID != r.ID || a.RequestStatus != adjust.StatusExpired {
		t.Fatalf("answer = %+v %v", a, err)
	}
}

// hold writes a closed month line and a budget hold of amount for u in month, as cmd/creatorclose
// would (one transaction: the deferred keys check the close row at commit).
func hold(t *testing.T, u string, month string, amount int64) int64 {
	t.Helper()
	var id int64
	err := pgx.BeginFunc(context.Background(), owner, func(tx pgx.Tx) error {
		var entry int64
		if err := tx.QueryRow(context.Background(), `INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, period_month, created_by, created_at)
			VALUES ($1, 'month_close', 0, format('month_close:%s:%s', $1::text, to_char($2::date, 'YYYY-MM')), $2, 'creatorclose', now()) RETURNING id`, u, month).Scan(&entry); err != nil {
			return err
		}
		if _, err := tx.Exec(context.Background(), `INSERT INTO creator_month_lines (period_month, user_id, full_lak, capped_lak, cut_lak, held_lak, final_lak,
			estimate_lak, month_close_entry_id, created_at) VALUES ($1, $2, $3, $3, $3, $3, 0, 0, $4, now())`, month, u, amount, entry); err != nil {
			return err
		}
		if err := tx.QueryRow(context.Background(), `INSERT INTO creator_budget_holds (period_month, user_id, amount_lak, created_at)
			VALUES ($1, $2, $3, now()) RETURNING id`, month, u, amount).Scan(&id); err != nil {
			return err
		}
		_, err := tx.Exec(context.Background(), `INSERT INTO creator_month_closes (period_month, budget_lak, cap_lak, reel_rate_lak, reel_floor_lak,
			photo_rate_lak, photo_floor_lak, floor_ratio_num, floor_ratio_den, full_lak, capped_lak, cut_lak, held_lak, final_lak,
			factor_num, factor_den, started_at, finished_at) VALUES ($1, 1, 1, 5, 3, 1.25, 0.75, 3, 5, 0, 0, 0, 0, 0, 1, 1, now(), now())
			ON CONFLICT DO NOTHING`, month)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func holdRequest(u, kind string, holdID int64, amount int) adjust.NewRequest {
	return adjust.NewRequest{UserID: u, Amount: amount, Reason: "budget allows the held cash now", RequestedBy: "staff-a",
		Target: adjust.TargetCreatorCash, CreatorKind: kind, HoldID: &holdID}
}

// TestHoldDecisionsOnPostgres (req. 9-10, 17): a hold is released or cancelled once, as a whole; the
// release writes hold_release:<hold> (netted by a guarantee top-up), the cancel writes nothing; the
// holds read shows the request and then the decided state.
func TestHoldDecisionsOnPostgres(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	u := user()
	svc := services()
	h1, h2 := hold(t, u, "2026-07-01", 90_000), hold(t, u, "2026-06-01", 40_000)
	for _, c := range []struct {
		n    adjust.NewRequest
		want string
	}{
		{holdRequest("someone-else", adjust.CashHoldRelease, h1, 0), "VALIDATION_ERROR"},
		{holdRequest(u, adjust.CashHoldRelease, h1, 10_000), "VALIDATION_ERROR"},
		{holdRequest(u, adjust.CashHoldRelease, 999_999_999, 0), "VALIDATION_ERROR"},
	} {
		if _, err := svc.Request(ctx, c.n); errCode(err) != c.want {
			t.Errorf("%+v: %v, want %s", c.n, err, c.want)
		}
	}
	rel, err := svc.Request(ctx, holdRequest(u, adjust.CashHoldRelease, h1, 90_000))
	if err != nil || rel.Amount != 90_000 || *rel.HoldID != h1 {
		t.Fatalf("release = %+v %v", rel, err)
	}
	if _, err := svc.Request(ctx, holdRequest(u, adjust.CashCancelHold, h1, 0)); errCode(err) != "HOLD_PENDING" {
		t.Errorf("second request: %v", err)
	}
	reads := creatorcashpg.New(pool)
	holds, err := reads.Holds(ctx, u, at.Add(-creatorcash.HoldRequestTTL))
	if err != nil || len(holds) != 2 || holds[0].ID != h1 || holds[0].RequestStatus != adjust.StatusPending || holds[0].RequestID != rel.ID || holds[0].Decided() {
		t.Fatalf("holds = %+v %v", holds, err)
	}
	// 0044's top-up of 25,000 for July nets the release to 65,000.
	if _, err := owner.Exec(ctx, `INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, period_month, approval_id, reason, created_by, created_at)
		VALUES ($1, 'guarantee_topup', 25000, $2, '2026-07-01', $2, 'founding creator guarantee', 'guarantee', now())`, u, "guarantee_topup:"+u+":2026-07"); err != nil {
		t.Fatal(err)
	}
	got, err := svc.Approve(ctx, rel.ID, "staff-b", "")
	if err != nil || got.CreatorEntryID == nil || got.Amount != 90_000 {
		t.Fatalf("approve release = %+v %v", got, err)
	}
	if n := count(t, `SELECT count(*) FROM creator_earnings WHERE id = $1 AND kind = 'hold_release' AND amount_lak = 65000 AND idempotency_key = $2`,
		*got.CreatorEntryID, "hold_release:"+strconv.FormatInt(h1, 10)); n != 1 {
		t.Error("hold_release row not netted or keyed by the hold")
	}
	if _, err := svc.Request(ctx, holdRequest(u, adjust.CashCancelHold, h1, 0)); errCode(err) != "HOLD_DECIDED" {
		t.Errorf("request on a decided hold: %v", err)
	}
	cancel, err := svc.Request(ctx, holdRequest(u, adjust.CashCancelHold, h2, 0))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := svc.Approve(ctx, cancel.ID, "staff-b", ""); err != nil || got.CreatorEntryID != nil {
		t.Fatalf("approve cancel = %+v %v", got, err)
	}
	if n := count(t, `SELECT count(*) FROM creator_earnings WHERE user_id = $1 AND kind = 'hold_release'`, u); n != 1 {
		t.Errorf("hold_release rows = %d", n)
	}
	holds, err = reads.Holds(ctx, u, at.Add(-creatorcash.HoldRequestTTL))
	if err != nil || !holds[0].Decided() || !holds[1].Decided() || holds[1].RequestKind != adjust.CashCancelHold {
		t.Errorf("holds after = %+v %v", holds, err)
	}
	if n := count(t, `SELECT count(*) FROM v_creator_cash_unapproved WHERE user_id = $1`, u); n != 0 {
		t.Errorf("reconcile view flags the netted release")
	}
}

// TestCreatorCashLockOrderOnPostgres (req. 10 step 1): the approval waits on the creators row before
// it locks the request, so a holder of the creators row never sees the request locked.
func TestCreatorCashLockOrderOnPostgres(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	u := user()
	svc := services()
	r, err := svc.Request(ctx, adjust.NewRequest{UserID: u, Amount: -5_000, Reason: "fake views found later", RequestedBy: "staff-a",
		Target: adjust.TargetCreatorCash, CreatorKind: adjust.CashFraudDeduction})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Exec(ctx, `INSERT INTO creators (user_id, updated_at) VALUES ($1, now())`, u); err != nil {
		t.Fatal(err)
	}
	holder, err := owner.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(ctx) }()
	if _, err := holder.Exec(ctx, `SELECT 1 FROM creators WHERE user_id = $1 FOR UPDATE`, u); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := svc.Approve(ctx, r.ID, "staff-b", "")
		done <- err
	}()
	time.Sleep(300 * time.Millisecond)
	if _, err := holder.Exec(ctx, `SELECT 1 FROM adjustment_requests WHERE id = $1 FOR UPDATE NOWAIT`, r.ID); err != nil {
		t.Fatalf("the request was locked before the creators row: %v", err)
	}
	select {
	case err := <-done:
		t.Fatalf("approval did not wait for the creators row: %v", err)
	default:
	}
	if err := holder.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if n := count(t, `SELECT count(*) FROM creator_earnings WHERE user_id = $1 AND kind = 'fraud_deduction' AND amount_lak = -5000`, u); n != 1 {
		t.Errorf("fraud rows = %d", n)
	}
}

// TestConcurrentCreatorCashApprovalsWriteOneRow: two approvers at once, one row, both see approved.
func TestConcurrentCreatorCashApprovalsWriteOneRow(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	u := user()
	svc := services()
	r, err := svc.Request(ctx, adjust.NewRequest{UserID: u, Amount: 7_000, Reason: "missing views added", RequestedBy: "staff-a",
		Target: adjust.TargetCreatorCash, CreatorKind: adjust.CashAdjustment})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Go(func() { _, errs[i] = svc.Approve(ctx, r.ID, "staff-b", "") })
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
	if n := count(t, `SELECT count(*) FROM creator_earnings WHERE user_id = $1`, u); n != 1 {
		t.Errorf("rows = %d", n)
	}
}

// TestCreatorCashKeyTakenIsAMoneyBug: a row already under the request's key while it is pending is
// refused with nothing written, and the reconcile view flags that row.
func TestCreatorCashKeyTakenIsAMoneyBug(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	u := user()
	svc := services()
	r, err := svc.Request(ctx, adjust.NewRequest{UserID: u, Amount: 3_000, Reason: "missing views added", RequestedBy: "staff-a",
		Target: adjust.TargetCreatorCash, CreatorKind: adjust.CashAdjustment})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Exec(ctx, `INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, approval_id, reason, created_by, created_at)
		VALUES ($1, 'adjustment', 3000, $2, $3, 'written by hand', 'someone', now())`, u, "adjustment:"+r.ID, r.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Approve(ctx, r.ID, "staff-b", ""); !errors.Is(err, creatorcash.ErrKeyTaken) {
		t.Fatalf("approve over a taken key: %v", err)
	}
	if got, _ := svc.Get(ctx, r.ID); got.Status != adjust.StatusPending {
		t.Errorf("status = %s", got.Status)
	}
	if n := count(t, `SELECT count(*) FROM v_creator_cash_unapproved WHERE user_id = $1`, u); n != 1 {
		t.Errorf("reconcile view rows = %d, want the hand-written one", n)
	}
	if rows, err := creatorcashpg.New(owner).Unapproved(ctx); err != nil || len(rows) == 0 {
		t.Errorf("Unapproved = %v %v", rows, err)
	}
}

// TestCreatorDisputeGuardsOnPostgres: the CHECKs and triggers of migration 00032 and the grants.
func TestCreatorDisputeGuardsOnPostgres(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	u := user()
	svc := services()
	d, err := svc.OpenDispute(ctx, dispute(u))
	if err != nil {
		t.Fatal(err)
	}
	for name, q := range map[string]string{
		"creator cash without approval": `INSERT INTO adjustment_requests (user_id, amount, reason, requested_by, requested_at, needs_approval, status, target, creator_kind)
			VALUES ('x', 5, 'reason here', 'a', now(), false, 'pending', 'creator_cash', 'adjustment')`,
		"positive fraud": `INSERT INTO adjustment_requests (user_id, amount, reason, requested_by, requested_at, needs_approval, status, target, creator_kind)
			VALUES ('x', 5, 'reason here', 'a', now(), true, 'pending', 'creator_cash', 'fraud_deduction')`,
		"hold kind without hold": `INSERT INTO adjustment_requests (user_id, amount, reason, requested_by, requested_at, needs_approval, status, target, creator_kind)
			VALUES ('x', 5, 'reason here', 'a', now(), true, 'pending', 'creator_cash', 'hold_release')`,
		"wallet with a kind": `INSERT INTO adjustment_requests (user_id, amount, reason, requested_by, requested_at, needs_approval, status, target, creator_kind)
			VALUES ('x', 5, 'reason here', 'a', now(), true, 'pending', 'wallet', 'adjustment')`,
		"update the creator":  `UPDATE creator_disputes SET user_id = 'other' WHERE id = '` + d.ID + `'`,
		"delete a dispute":    `DELETE FROM creator_disputes WHERE id = '` + d.ID + `'`,
		"corrected no pay_by": `UPDATE creator_disputes SET status = 'corrected', resolved_by = 'b', resolved_at = now(), decision_reason = 'fixed it' WHERE id = '` + d.ID + `'`,
	} {
		if _, err := pool.Exec(ctx, q); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := svc.NoChange(ctx, d.ID, "staff-a", "the statement is right"); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Exec(ctx, `UPDATE creator_disputes SET decision_reason = 'changed later' WHERE id = $1`, d.ID); pgCode(err) != "23001" {
		t.Errorf("closed dispute changed: %v", err)
	}
}

// TestEntryCorrectionOnPostgres (00065): a creator cash row no approved request wrote stays in the
// reconcile view while its correction is pending or rejected; the approved correction clears it and
// its audit rows carry corrects_entry_id; a second correction of the row is refused, by the service
// and by the index.
func TestEntryCorrectionOnPostgres(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	u := user()
	svc := services()
	var bad int64
	if err := owner.QueryRow(ctx, `INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, approval_id, reason, created_by, created_at)
		VALUES ($1, 'adjustment', 5000, $2, 'hand', 'written by hand', 'someone', now()) RETURNING id`, u, "adjustment:hand:"+u).Scan(&bad); err != nil {
		t.Fatal(err)
	}
	listed := func() int { return count(t, `SELECT count(*) FROM v_creator_cash_unapproved WHERE user_id = $1`, u) }
	fix := adjust.NewRequest{UserID: u, Amount: -5000, Reason: "reverses the row written by hand", RequestedBy: "staff-a",
		Target: adjust.TargetCreatorCash, CreatorKind: adjust.CashFraudDeduction, CorrectsEntryID: &bad}

	rejected, err := svc.Request(ctx, fix)
	if err != nil || rejected.Status != adjust.StatusPending || rejected.CorrectsEntryID == nil || *rejected.CorrectsEntryID != bad {
		t.Fatalf("request = %+v %v", rejected, err)
	}
	if _, err := svc.Reject(ctx, rejected.ID, "staff-b", "wrong amount, ask again"); err != nil {
		t.Fatal(err)
	}
	if n := listed(); n != 1 {
		t.Errorf("after a rejected correction the view lists %d rows, want 1", n)
	}
	first, err := svc.Request(ctx, fix)
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.Request(ctx, fix)
	if err != nil {
		t.Fatal(err)
	}
	if n := listed(); n != 1 {
		t.Errorf("with pending corrections the view lists %d rows, want 1", n)
	}

	got, err := svc.Approve(ctx, first.ID, "staff-b", "")
	if err != nil || got.Status != adjust.StatusApproved || got.CreatorEntryID == nil || *got.CorrectsEntryID != bad {
		t.Fatalf("approve = %+v %v", got, err)
	}
	if n := listed(); n != 0 {
		t.Errorf("after the approved correction the view lists %d rows, want 0", n)
	}
	if n := count(t, `SELECT count(*) FROM audit_log WHERE subject_id = $1 AND action IN ('adjustment.requested', 'adjustment.approved')
		AND (after->>'corrects_entry_id')::bigint = $2`, first.ID, bad); n != 2 {
		t.Errorf("audit rows naming the entry = %d, want 2", n)
	}

	if _, err := svc.Approve(ctx, second.ID, "staff-b", ""); errCode(err) != "ENTRY_CORRECTED" {
		t.Errorf("second approval: %v", err)
	}
	if n := count(t, `SELECT count(*) FROM creator_earnings WHERE user_id = $1`, u); n != 2 {
		t.Errorf("creator_earnings rows = %d, want the bad row and one correction", n)
	}
	if _, err := svc.Request(ctx, fix); errCode(err) != "VALIDATION_ERROR" {
		t.Errorf("request after the correction: %v", err)
	}
	_, err = owner.Exec(ctx, `UPDATE adjustment_requests SET status = 'approved', decided_by = 'staff-b', decided_at = now(), creator_entry_id = $2
		WHERE id = $1`, second.ID, *got.CreatorEntryID)
	if pgCode(err) != "23505" || !strings.Contains(err.Error(), "adjustment_requests_corrects_entry_idx") {
		t.Errorf("second approved correction written by hand: %v", err)
	}
}

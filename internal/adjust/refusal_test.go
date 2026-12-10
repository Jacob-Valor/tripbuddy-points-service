package adjust_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/adjust"
	"github.com/paperplanehq/tripbuddy-points-service/internal/audit"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// desk is an in-memory refusal store plus the vouchers it refuses; a failing transaction restores
// it, like Postgres.
type desk struct {
	reqs     map[string]adjust.Refusal
	vouchers map[int64]ledger.Voucher
	audits   []audit.Entry
	refunds  int // refund entries written
	listed   adjust.RefusalFilter
	seq      int
	failOn   string
}

var errDesk = errors.New("injected failure")

func newDesk() *desk {
	return &desk{reqs: map[string]adjust.Refusal{}, vouchers: map[int64]ledger.Voucher{
		7: {ID: 7, UserID: "u1", VendorID: "v1", CostPoints: 500, Status: ledger.VoucherIssued},
		8: {ID: 8, UserID: "u2", VendorID: "v1", CostPoints: 300, Status: ledger.VoucherRedeemed},
	}}
}

func (d *desk) fail(m string) error {
	if d.failOn == m {
		return errDesk
	}
	return nil
}

func (d *desk) InRefusalTx(_ context.Context, fn func(adjust.RefusalTx) error) error {
	reqs, vs, audits, refunds := maps.Clone(d.reqs), maps.Clone(d.vouchers), slices.Clone(d.audits), d.refunds
	if err := fn(d); err != nil {
		d.reqs, d.vouchers, d.audits, d.refunds = reqs, vs, audits, refunds
		return err
	}
	return nil
}

func (d *desk) open(id int64) bool {
	for _, r := range d.reqs {
		if r.VoucherID == id && (r.Status == adjust.StatusPending || r.Status == adjust.StatusApproved) {
			return true
		}
	}
	return false
}

func (d *desk) InsertRefusal(_ context.Context, r adjust.Refusal) (adjust.Refusal, bool, error) {
	if err := d.fail("InsertRefusal"); err != nil {
		return adjust.Refusal{}, false, err
	}
	if d.open(r.VoucherID) {
		return adjust.Refusal{}, false, nil
	}
	d.seq++
	r.ID = fmt.Sprintf("rf-%d", d.seq)
	d.reqs[r.ID] = r
	return r, true, nil
}

func (d *desk) LockRefusal(_ context.Context, id string) (adjust.Refusal, bool, error) {
	r, ok := d.reqs[id]
	return r, ok, d.fail("LockRefusal")
}

func (d *desk) DecideRefusal(_ context.Context, r adjust.Refusal) (adjust.Refusal, error) {
	if err := d.fail("DecideRefusal"); err != nil {
		return adjust.Refusal{}, err
	}
	if r.Status != adjust.StatusWithdrawn && r.DecidedBy == r.RequestedBy { // the second-person CHECK
		return adjust.Refusal{}, errors.New("voucher_refusal_second_person")
	}
	d.reqs[r.ID] = r
	return r, nil
}

func (d *desk) ExpireRefusals(_ context.Context, now time.Time, ttl time.Duration, reason string) ([]adjust.Refusal, error) {
	if err := d.fail("ExpireRefusals"); err != nil {
		return nil, err
	}
	var out []adjust.Refusal
	for id, r := range d.reqs {
		if r.Status != adjust.StatusPending || r.RequestedAt.After(now.Add(-ttl)) {
			continue
		}
		at := r.RequestedAt.Add(ttl)
		r.Status, r.DecidedBy, r.DecidedAt, r.DecisionReason = adjust.StatusExpired, adjust.SystemActor, &at, reason
		d.reqs[id] = r
		out = append(out, r)
	}
	return out, nil
}

func (d *desk) Audit(_ context.Context, e audit.Entry) error {
	if err := d.fail("Audit"); err != nil {
		return err
	}
	if err := e.Validate(); err != nil {
		return err
	}
	d.audits = append(d.audits, e)
	return nil
}

func (d *desk) check(id int64) (ledger.Voucher, error) {
	v, ok := d.vouchers[id]
	switch {
	case !ok:
		return ledger.Voucher{}, apperr.New(apperr.NotFound, ledger.CodeVoucherNotFound, "no")
	case v.Status != ledger.VoucherIssued:
		return ledger.Voucher{}, apperr.New(apperr.Conflict, ledger.CodeVoucherClosed, v.Status)
	}
	return v, nil
}

func (d *desk) Voucher(_ context.Context, id int64) (ledger.Voucher, error) {
	if err := d.fail("Voucher"); err != nil {
		return ledger.Voucher{}, err
	}
	return d.check(id)
}

func (d *desk) Refuse(_ context.Context, id int64) (ledger.Voucher, error) {
	if err := d.fail("Refuse"); err != nil {
		return ledger.Voucher{}, err
	}
	v, err := d.check(id)
	if err != nil {
		return v, err
	}
	d.refunds++
	entry := int64(100 + d.refunds)
	v.Status, v.RefundEntryID = ledger.VoucherRefused, &entry
	d.vouchers[id] = v
	return v, nil
}

func (d *desk) GetRefusal(_ context.Context, id string) (adjust.Refusal, bool, error) {
	r, ok := d.reqs[id]
	return r, ok, d.fail("GetRefusal")
}

func (d *desk) ListRefusals(_ context.Context, f adjust.RefusalFilter) ([]adjust.Refusal, error) {
	d.listed = f
	var out []adjust.Refusal
	for _, r := range d.reqs {
		if f.Status == "" || r.Status == f.Status {
			out = append(out, r)
		}
	}
	return out, d.fail("ListRefusals")
}

func refusals(d *desk, now *time.Time) *adjust.Refusals {
	return adjust.NewRefusals(d, func() time.Time { return *now })
}

func TestRefusalRequestValidation(t *testing.T) {
	now := at
	s := refusals(newDesk(), &now)
	cases := []struct {
		n    adjust.NewRefusal
		want string
	}{
		{adjust.NewRefusal{VoucherID: 7, Reason: "  ", RequestedBy: "a"}, "REASON_REQUIRED"},
		{adjust.NewRefusal{VoucherID: 7, Reason: "shop refused it"}, "VALIDATION_ERROR"},
		{adjust.NewRefusal{VoucherID: 0, Reason: "shop refused it", RequestedBy: "a"}, "VALIDATION_ERROR"},
		{adjust.NewRefusal{VoucherID: 9, Reason: "shop refused it", RequestedBy: "a"}, ledger.CodeVoucherNotFound},
		{adjust.NewRefusal{VoucherID: 8, Reason: "shop refused it", RequestedBy: "a"}, ledger.CodeVoucherClosed},
	}
	for _, c := range cases {
		if _, err := s.Request(context.Background(), c.n); code(err) != c.want {
			t.Errorf("%+v: %v, want %s", c.n, err, c.want)
		}
	}
}

func TestRefusalApproveOnceBySecondPerson(t *testing.T) {
	ctx := context.Background()
	now := at
	d := newDesk()
	s := refusals(d, &now)
	r, err := s.Request(ctx, adjust.NewRefusal{VoucherID: 7, Reason: " shop refused it ", RequestedBy: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != adjust.StatusPending || r.UserID != "u1" || r.VendorID != "v1" || r.CostPoints != 500 || r.Reason != "shop refused it" || !r.RequestedAt.Equal(at) {
		t.Fatalf("request = %+v", r)
	}
	if d.refunds != 0 || d.vouchers[7].Status != ledger.VoucherIssued {
		t.Fatal("a request alone moved points")
	}
	if _, err := s.Request(ctx, adjust.NewRefusal{VoucherID: 7, Reason: "asked again", RequestedBy: "bob"}); code(err) != ledger.CodeRefundRequested {
		t.Errorf("second request = %v", err)
	}
	if _, err := s.Approve(ctx, r.ID, "alice", ""); code(err) != "SAME_APPROVER" {
		t.Errorf("self approve = %v", err)
	}
	if _, err := s.Approve(ctx, r.ID, "", ""); code(err) != "VALIDATION_ERROR" {
		t.Errorf("no approver = %v", err)
	}
	// The voucher's owner (u1) never approves its refund, by subject or by app_sub.
	if _, err := s.Approve(ctx, r.ID, "u1", ""); code(err) != "SELF_ADJUSTMENT" {
		t.Errorf("owner approve = %v", err)
	}
	if _, err := s.Approve(ctx, r.ID, "dave", "u1"); code(err) != "SELF_ADJUSTMENT" {
		t.Errorf("owner approve by app_sub = %v", err)
	}
	if d.refunds != 0 || d.vouchers[7].Status != ledger.VoucherIssued {
		t.Fatal("a refused approval moved points")
	}
	now = at.Add(time.Hour)
	got, err := s.Approve(ctx, r.ID, "bob", "")
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != adjust.StatusApproved || got.DecidedBy != "bob" || got.RefundEntryID == nil || *got.RefundEntryID != 101 || !got.DecidedAt.Equal(now) {
		t.Errorf("approved = %+v", got)
	}
	again, err := s.Approve(ctx, r.ID, "carol", "")
	if err != nil || again.DecidedBy != "bob" || d.refunds != 1 {
		t.Errorf("retry = %+v, %v, refunds %d", again, err, d.refunds)
	}
	if _, err := s.Reject(ctx, r.ID, "carol", "too late now"); code(err) != "ALREADY_DECIDED" {
		t.Errorf("reject approved = %v", err)
	}
	if _, err := s.Request(ctx, adjust.NewRefusal{VoucherID: 7, Reason: "and again", RequestedBy: "bob"}); code(err) != ledger.CodeVoucherClosed {
		t.Errorf("request after refund = %v", err)
	}
	actions := []string{}
	for _, e := range d.audits {
		actions = append(actions, e.Action)
		if e.SubjectType != "voucher_refusal" || e.SubjectID != r.ID {
			t.Errorf("audit subject = %s %s", e.SubjectType, e.SubjectID)
		}
	}
	if !slices.Equal(actions, []string{"voucher_refund.requested", "voucher_refund.approved"}) {
		t.Errorf("audit = %v", actions)
	}
	if _, err := s.Approve(ctx, "nope", "bob", ""); code(err) != "NOT_FOUND" {
		t.Errorf("unknown = %v", err)
	}
}

func TestRefusalApproveVoucherClosedMeanwhile(t *testing.T) {
	ctx := context.Background()
	now := at
	d := newDesk()
	s := refusals(d, &now)
	r, err := s.Request(ctx, adjust.NewRefusal{VoucherID: 7, Reason: "shop refused it", RequestedBy: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	v := d.vouchers[7]
	v.Status = ledger.VoucherExpired // the expiry job refunded it first
	d.vouchers[7] = v
	if _, err := s.Approve(ctx, r.ID, "bob", ""); code(err) != ledger.CodeVoucherClosed {
		t.Errorf("approve = %v", err)
	}
	if got := d.reqs[r.ID]; got.Status != adjust.StatusPending || d.refunds != 0 || len(d.audits) != 1 {
		t.Errorf("rolled back: %+v, refunds %d, audits %d", got, d.refunds, len(d.audits))
	}
	got, err := s.Reject(ctx, r.ID, "bob", "voucher expired before approval")
	if err != nil || got.Status != adjust.StatusRejected || got.DecisionReason != "voucher expired before approval" {
		t.Errorf("reject = %+v, %v", got, err)
	}
}

func TestRefusalWithdrawRejectAndExpire(t *testing.T) {
	ctx := context.Background()
	now := at
	d := newDesk()
	d.vouchers[9] = ledger.Voucher{ID: 9, UserID: "u3", VendorID: "v2", CostPoints: 100, Status: ledger.VoucherIssued}
	s := refusals(d, &now)
	a, _ := s.Request(ctx, adjust.NewRefusal{VoucherID: 7, Reason: "shop refused it", RequestedBy: "alice"})
	got, err := s.Reject(ctx, a.ID, "alice", "asked by mistake")
	if err != nil || got.Status != adjust.StatusWithdrawn || got.DecidedBy != "alice" {
		t.Fatalf("withdraw = %+v, %v", got, err)
	}
	if _, err := s.Reject(ctx, a.ID, "bob", "short"); code(err) != "ALREADY_DECIDED" {
		t.Errorf("reject withdrawn = %v", err)
	}
	if _, err := s.Reject(ctx, a.ID, "bob", ""); code(err) != "REASON_REQUIRED" {
		t.Errorf("no reason = %v", err)
	}
	if _, err := s.Reject(ctx, a.ID, "", "a reason"); code(err) != "VALIDATION_ERROR" {
		t.Errorf("no actor = %v", err)
	}
	// Withdrawn frees the voucher for a new request; this one waits 72 h and expires.
	b, err := s.Request(ctx, adjust.NewRefusal{VoucherID: 7, Reason: "shop refused it", RequestedBy: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	c, _ := s.Request(ctx, adjust.NewRefusal{VoucherID: 9, Reason: "shop refused it", RequestedBy: "alice"})
	now = at.Add(adjust.RequestTTL)
	if _, err := s.Approve(ctx, b.ID, "bob", ""); code(err) != "ADJUSTMENT_EXPIRED" {
		t.Errorf("approve at expiry = %v", err)
	}
	stored := d.reqs[b.ID]
	if stored.Status != adjust.StatusExpired || stored.DecidedBy != adjust.SystemActor || !stored.DecidedAt.Equal(b.ExpiresAt()) || d.refunds != 0 {
		t.Errorf("expired = %+v", stored)
	}
	if _, err := s.Reject(ctx, b.ID, "bob", "a reason"); code(err) != "ADJUSTMENT_EXPIRED" {
		t.Errorf("reject expired = %v", err)
	}
	list, err := s.List(ctx, adjust.RefusalFilter{Status: adjust.StatusPending})
	if err != nil || len(list) != 0 || d.reqs[c.ID].Status != adjust.StatusExpired || d.listed.Limit != adjust.DefaultListLimit {
		t.Errorf("list = %+v, %v; c = %+v", list, err, d.reqs[c.ID])
	}
	if got, err := s.Get(ctx, c.ID); err != nil || got.Status != adjust.StatusExpired {
		t.Errorf("get = %+v, %v", got, err)
	}
	if _, err := s.Get(ctx, "nope"); code(err) != "NOT_FOUND" {
		t.Errorf("get unknown = %v", err)
	}
	if _, err := s.List(ctx, adjust.RefusalFilter{Limit: 999}); err != nil || d.listed.Limit != adjust.MaxListLimit {
		t.Errorf("clamp = %d, %v", d.listed.Limit, err)
	}
	if _, err := s.List(ctx, adjust.RefusalFilter{Status: "open"}); code(err) != "VALIDATION_ERROR" {
		t.Errorf("bad status = %v", err)
	}
	var expiries int
	for _, e := range d.audits {
		if e.Action == "voucher_refund.expired" {
			expiries++
			if e.Actor != adjust.SystemActor {
				t.Errorf("expiry actor %s", e.Actor)
			}
		}
	}
	if expiries != 2 {
		t.Errorf("expiry audits = %d", expiries)
	}
}

// TestRefusalFailuresRollBack: any storage failure fails the whole action and leaves nothing behind.
func TestRefusalFailuresRollBack(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct{ fail, action string }{
		{"Voucher", "request"}, {"InsertRefusal", "request"}, {"Audit", "request"},
		{"LockRefusal", "approve"}, {"Refuse", "approve"}, {"DecideRefusal", "approve"}, {"Audit", "approve"},
		{"DecideRefusal", "reject"}, {"Audit", "reject"}, {"DecideRefusal", "expire"}, {"Audit", "expire"},
		{"ExpireRefusals", "list"}, {"ListRefusals", "list"}, {"GetRefusal", "get"}, {"ExpireRefusals", "get"}, {"Audit", "expireall"},
	} {
		t.Run(c.action+"/"+c.fail, func(t *testing.T) {
			now := at
			d := newDesk()
			s := refusals(d, &now)
			r, err := s.Request(ctx, adjust.NewRefusal{VoucherID: 7, Reason: "shop refused it", RequestedBy: "alice"})
			if c.action == "request" {
				d.reqs, d.audits = map[string]adjust.Refusal{}, nil
			} else if err != nil {
				t.Fatal(err)
			}
			audits := len(d.audits)
			d.failOn = c.fail
			switch c.action {
			case "request":
				_, err = s.Request(ctx, adjust.NewRefusal{VoucherID: 7, Reason: "shop refused it", RequestedBy: "alice"})
			case "approve":
				_, err = s.Approve(ctx, r.ID, "bob", "")
			case "reject":
				_, err = s.Reject(ctx, r.ID, "bob", "not refused")
			case "expire":
				now = at.Add(adjust.RequestTTL)
				_, err = s.Approve(ctx, r.ID, "bob", "")
			case "list":
				_, err = s.List(ctx, adjust.RefusalFilter{})
			case "get":
				_, err = s.Get(ctx, r.ID)
			case "expireall":
				now = at.Add(adjust.RequestTTL)
				_, err = s.List(ctx, adjust.RefusalFilter{})
			}
			if !errors.Is(err, errDesk) {
				t.Fatalf("err = %v", err)
			}
			if len(d.audits) != audits || d.refunds != 0 || d.vouchers[7].Status != ledger.VoucherIssued {
				t.Error("a failed action left rows behind")
			}
			if c.action != "request" && d.reqs[r.ID].Status != adjust.StatusPending {
				t.Errorf("request = %+v", d.reqs[r.ID])
			}
		})
	}
}

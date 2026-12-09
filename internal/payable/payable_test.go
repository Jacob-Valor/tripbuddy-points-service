package payable_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/audit"
	"github.com/paperplanehq/tripbuddy-points-service/internal/payable"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// voucher is a redeemed voucher the mem repo can post.
type voucher struct {
	vendor string
	share  int64
	month  time.Time
}

// mem is an in-memory payable.Repo. A transaction works on a copy that is kept only when fn
// succeeds, as Postgres would roll it back.
type mem struct {
	vouchers map[int64]voucher
	entries  []payable.Entry // owed lines carry RequestID "v<id>"
	reqs     map[string]payable.Request
	disputes map[string]payable.Dispute
	audits   []audit.Entry
	seq      int
}

func newMem() *mem {
	return &mem{vouchers: map[int64]voucher{}, reqs: map[string]payable.Request{}, disputes: map[string]payable.Dispute{}}
}

func (m *mem) clone() *mem {
	c := newMem()
	maps.Copy(c.vouchers, m.vouchers)
	maps.Copy(c.reqs, m.reqs)
	maps.Copy(c.disputes, m.disputes)
	c.entries = append([]payable.Entry(nil), m.entries...)
	c.audits = append([]audit.Entry(nil), m.audits...)
	c.seq = m.seq
	return c
}

func (m *mem) posted(id int64) bool {
	for _, e := range m.entries {
		if e.Kind == payable.EntryOwed && e.RequestID == fmt.Sprintf("v%d", id) {
			return true
		}
	}
	return false
}

func (m *mem) post(vendor string, now time.Time, limit int) int {
	n := 0
	for id := int64(1); id <= int64(len(m.vouchers)) && n < limit; id++ {
		v, ok := m.vouchers[id]
		if !ok || (vendor != "" && v.vendor != vendor) || m.posted(id) {
			continue
		}
		m.entries = append(m.entries, payable.Entry{VendorID: v.vendor, Kind: payable.EntryOwed, AmountLAK: v.share, LaoMonth: v.month,
			RequestID: fmt.Sprintf("v%d", id), CreatedAt: now})
		n++
	}
	return n
}

func (m *mem) exists(vendor string) bool {
	for _, v := range m.vouchers {
		if v.vendor == vendor {
			return true
		}
	}
	return false
}

func (m *mem) payable(vendor string, month time.Time) payable.Payable {
	var p payable.Payable
	for _, e := range m.entries {
		if e.VendorID != vendor {
			continue
		}
		p.Balance += e.AmountLAK
		switch e.Kind {
		case payable.EntryOwed:
			if !e.LaoMonth.After(month) {
				p.OwedThrough += e.AmountLAK
			}
		case payable.EntryPaid:
			p.Paid -= e.AmountLAK
		case payable.EntryRefunded:
			p.Refunded += e.AmountLAK
		}
	}
	for _, d := range m.disputes {
		if d.VendorID == vendor && d.Status == payable.DisputeOpen {
			dm, _ := payable.ParseMonth(d.Month)
			if !dm.After(month) {
				p.Held += d.HeldLAK
			}
		}
	}
	return p
}

func (m *mem) Vendors(context.Context) ([]payable.Vendor, error) { return nil, nil }
func (m *mem) Exists(_ context.Context, v string) (bool, error)  { return m.exists(v), nil }
func (m *mem) Get(_ context.Context, id string) (payable.Request, bool, error) {
	r, ok := m.reqs[id]
	return r, ok, nil
}
func (m *mem) List(_ context.Context, f payable.Filter) ([]payable.Request, error) {
	var out []payable.Request
	for _, r := range m.reqs {
		if (f.Status == "" || r.Status == f.Status) && len(out) < f.Limit {
			out = append(out, r)
		}
	}
	return out, nil
}
func (m *mem) Disputes(context.Context, payable.Filter) ([]payable.Dispute, error) { return nil, nil }

func (m *mem) StatementData(_ context.Context, vendor string, month time.Time) (payable.StatementData, error) {
	var d payable.StatementData
	for _, e := range m.entries {
		if e.VendorID != vendor {
			continue
		}
		switch {
		case e.LaoMonth.Before(month):
			d.Opening += e.AmountLAK
		case e.LaoMonth.Equal(month) && e.Kind == payable.EntryOwed:
			d.Owed += e.AmountLAK
			d.OwedLines++
		case e.LaoMonth.Equal(month) && e.Kind == payable.EntryPaid:
			d.Paid += e.AmountLAK
		case e.LaoMonth.Equal(month) && e.Kind == payable.EntryRefunded:
			d.Refunded += e.AmountLAK
		}
		if !e.LaoMonth.After(month) {
			d.Closing += e.AmountLAK
		}
	}
	d.Payable = m.payable(vendor, month)
	return d, nil
}

func (m *mem) PostOwed(_ context.Context, now time.Time, limit int) (int, error) {
	return m.post("", now, limit), nil
}

func (m *mem) InTx(_ context.Context, fn func(payable.Tx) error) error {
	t := &memTx{m: m.clone()}
	if err := fn(t); err != nil {
		return err
	}
	*m = *t.m
	return nil
}

type memTx struct{ m *mem }

func (t *memTx) LockVendor(_ context.Context, v string) (bool, error) { return t.m.exists(v), nil }
func (t *memTx) PostOwed(_ context.Context, v string, now time.Time) (int, error) {
	return t.m.post(v, now, 1<<30), nil
}
func (t *memTx) Payable(_ context.Context, v string, month time.Time) (payable.Payable, error) {
	return t.m.payable(v, month), nil
}
func (t *memTx) Insert(_ context.Context, r payable.Request) (payable.Request, error) {
	t.m.seq++
	r.ID = fmt.Sprintf("r%d", t.m.seq)
	t.m.reqs[r.ID] = r
	return r, nil
}
func (t *memTx) Lock(_ context.Context, id string) (payable.Request, bool, error) {
	r, ok := t.m.reqs[id]
	return r, ok, nil
}
func (t *memTx) Decide(_ context.Context, r payable.Request) (payable.Request, error) {
	if t.m.reqs[r.ID].Status != payable.StatusPending {
		return payable.Request{}, errors.New("not pending")
	}
	t.m.reqs[r.ID] = r
	return r, nil
}
func (t *memTx) Expire(_ context.Context, now time.Time, ttl time.Duration, reason string) ([]payable.Request, error) {
	var out []payable.Request
	for id, r := range t.m.reqs {
		if r.Status == payable.StatusPending && !r.CreatedAt.After(now.Add(-ttl)) {
			at := r.CreatedAt.Add(ttl)
			r.Status, r.DecidedBy, r.DecidedAt, r.DecisionReason = payable.StatusExpired, payable.SystemActor, &at, reason
			t.m.reqs[id] = r
			out = append(out, r)
		}
	}
	return out, nil
}
func (t *memTx) AppendEntry(_ context.Context, e payable.Entry) error {
	for _, x := range t.m.entries {
		if x.Kind != payable.EntryOwed && x.RequestID == e.RequestID {
			return errors.New("duplicate idempotency key")
		}
	}
	t.m.entries = append(t.m.entries, e)
	return nil
}
func (t *memTx) OwedLine(_ context.Context, id int64) (payable.OwedLine, bool, error) {
	v, ok := t.m.vouchers[id]
	if !ok || !t.m.posted(id) {
		return payable.OwedLine{}, false, nil
	}
	return payable.OwedLine{VendorID: v.vendor, LaoMonth: v.month, AmountLAK: v.share}, true, nil
}
func (t *memTx) InsertDispute(_ context.Context, d payable.Dispute) (payable.Dispute, error) {
	for _, x := range t.m.disputes {
		if x.Status == payable.DisputeOpen && d.VoucherID != nil && x.VoucherID != nil && *x.VoucherID == *d.VoucherID {
			return payable.Dispute{}, payable.ErrDisputeOpen
		}
	}
	t.m.seq++
	d.ID = fmt.Sprintf("d%d", t.m.seq)
	t.m.disputes[d.ID] = d
	return d, nil
}
func (t *memTx) LockDispute(_ context.Context, id string) (payable.Dispute, bool, error) {
	d, ok := t.m.disputes[id]
	return d, ok, nil
}
func (t *memTx) CloseDispute(_ context.Context, d payable.Dispute) (payable.Dispute, error) {
	t.m.disputes[d.ID] = d
	return d, nil
}
func (t *memTx) Audit(_ context.Context, e audit.Entry) error {
	if err := e.Validate(); err != nil {
		return err
	}
	t.m.audits = append(t.m.audits, e)
	return nil
}

var (
	nov = time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	dec = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	// 4 Dec 2026 10:00 Lao: November's statement is ready (3rd), disputes still open (7th).
	dec4 = time.Date(2026, 12, 4, 3, 0, 0, 0, time.UTC)
)

func code(err error) string {
	var e *apperr.Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

func clock(t *time.Time) func() time.Time { return func() time.Time { return *t } }

// seeded: vendor v1 redeemed three vouchers in November (10,000 + 5,000 + 2,500 LAK) and one in
// December; v2 one in November.
func seeded(now *time.Time) (*mem, *payable.Service) {
	m := newMem()
	m.vouchers[1] = voucher{"v1", 10_000, nov}
	m.vouchers[2] = voucher{"v1", 5_000, nov}
	m.vouchers[3] = voucher{"v2", 7_000, nov}
	m.vouchers[4] = voucher{"v1", 2_500, nov}
	m.vouchers[5] = voucher{"v1", 9_999, dec}
	return m, payable.NewService(m, clock(now))
}

func pay(vendor string, amount int64) payable.NewRequest {
	return payable.NewRequest{Kind: payable.KindPayment, VendorID: vendor, Month: "2026-11", AmountLAK: amount,
		BankReference: "BCEL-123", Reason: "November statement", RequestedBy: "staff-a"}
}

func TestPrepare(t *testing.T) {
	cases := []struct {
		name string
		n    func(n *payable.NewRequest)
		at   time.Time
		code string
	}{
		{"ok", func(*payable.NewRequest) {}, dec4, ""},
		{"short reason", func(n *payable.NewRequest) { n.Reason = " ok " }, dec4, audit.CodeReasonRequired},
		{"bad vendor", func(n *payable.NewRequest) { n.VendorID = "v 1" }, dec4, "VALIDATION_ERROR"},
		{"bad month", func(n *payable.NewRequest) { n.Month = "2026-13" }, dec4, "VALIDATION_ERROR"},
		{"kind", func(n *payable.NewRequest) { n.Kind = "credit" }, dec4, "VALIDATION_ERROR"},
		{"zero", func(n *payable.NewRequest) { n.AmountLAK = 0 }, dec4, "VALIDATION_ERROR"},
		{"above cap", func(n *payable.NewRequest) { n.AmountLAK = payable.MaxAmountLAK + 1 }, dec4, "VALIDATION_ERROR"},
		{"no bank reference", func(n *payable.NewRequest) { n.BankReference = "  " }, dec4, "VALIDATION_ERROR"},
		{"no requester", func(n *payable.NewRequest) { n.RequestedBy = "" }, dec4, "VALIDATION_ERROR"},
		{"month running", func(n *payable.NewRequest) { n.Month = "2026-12" }, dec4, "MONTH_NOT_FINISHED"},
		// 2 Dec Lao: November ended but its statement is not ready until the 3rd.
		{"before the 3rd", func(*payable.NewRequest) {}, time.Date(2026, 12, 2, 16, 59, 0, 0, time.UTC), "STATEMENT_NOT_READY"},
		{"ready at Lao midnight", func(*payable.NewRequest) {}, time.Date(2026, 12, 2, 17, 0, 0, 0, time.UTC), ""},
		// A refund of a returned payment needs no ready statement, only a finished month.
		{"refund on the 1st", func(n *payable.NewRequest) { n.Kind = payable.KindRefund }, time.Date(2026, 11, 30, 17, 30, 0, 0, time.UTC), ""},
	}
	for _, c := range cases {
		n := pay("v1", 1000)
		c.n(&n)
		r, err := payable.Prepare(n, c.at)
		if code(err) != c.code {
			t.Errorf("%s: err = %v, want %s", c.name, err, c.code)
		}
		if err == nil && (r.Status != payable.StatusPending || r.Month != n.Month || r.BankReference != strings.TrimSpace(n.BankReference)) {
			t.Errorf("%s: %+v", c.name, r)
		}
	}
}

func TestCalendar(t *testing.T) {
	c := payable.CalendarOf(nov)
	lao := func(t time.Time) string { return t.Add(7 * time.Hour).Format("2006-01-02 15:04") }
	if lao(c.ReadyOn) != "2026-12-03 00:00" || lao(c.DisputesBy) != "2026-12-08 00:00" || lao(c.PayBy) != "2026-12-11 00:00" {
		t.Errorf("calendar %s %s %s", lao(c.ReadyOn), lao(c.DisputesBy), lao(c.PayBy))
	}
	if payable.IsLate(nov, time.Date(2026, 12, 7, 16, 59, 0, 0, time.UTC)) || !payable.IsLate(nov, time.Date(2026, 12, 7, 17, 0, 0, 0, time.UTC)) {
		t.Error("late is from the 8th, Lao time")
	}
	if got := payable.LaoMonth(time.Date(2026, 11, 30, 17, 0, 0, 0, time.UTC)); !got.Equal(dec) {
		t.Errorf("LaoMonth of 1 Dec 00:00 Lao = %s", got)
	}
}

// TestPaymentNeedsASecondPersonAndNeverExceedsWhatIsOwed: the requester cannot approve; the second
// person's approval writes exactly one paid line, and no payment takes more than the November lines.
func TestPaymentNeedsASecondPersonAndNeverExceedsWhatIsOwed(t *testing.T) {
	now := dec4
	m, svc := seeded(&now)
	ctx := context.Background()
	if _, err := svc.RequestPayment(ctx, pay("v1", 17_501)); code(err) != "INSUFFICIENT_BALANCE" {
		t.Fatalf("above November's 17,500 owed: %v", err)
	}
	if _, err := svc.RequestPayment(ctx, pay("nobody", 1)); code(err) != "NOT_FOUND" {
		t.Fatalf("unknown vendor: %v", err)
	}
	r, err := svc.RequestPayment(ctx, pay("v1", 17_500))
	if err != nil {
		t.Fatal(err)
	}
	if len(m.entries) != 4 {
		t.Errorf("the request posts the vendor's owed lines first: %d lines", len(m.entries))
	}
	if _, err := svc.Approve(ctx, r.ID, "staff-a"); code(err) != "SAME_APPROVER" {
		t.Fatalf("requester approved: %v", err)
	}
	got, err := svc.Approve(ctx, r.ID, "staff-b")
	if err != nil || got.Status != payable.StatusApproved || got.DecidedBy != "staff-b" {
		t.Fatalf("approve: %+v %v", got, err)
	}
	again, err := svc.Approve(ctx, r.ID, "staff-c")
	if err != nil || again.DecidedBy != "staff-b" {
		t.Fatalf("retry: %+v %v", again, err)
	}
	p := m.payable("v1", nov)
	if p.Paid != 17_500 || p.Available() != 0 || p.Balance != 9_999 {
		t.Errorf("after payment: %+v", p)
	}
	// A second request for the same statement passes nothing more.
	if _, err := svc.RequestPayment(ctx, pay("v1", 1)); code(err) != "INSUFFICIENT_BALANCE" {
		t.Errorf("second payment: %v", err)
	}
	if n := len(m.audits); n != 2 || m.audits[0].Action != "vendor_payment.requested" || m.audits[1].Action != "vendor_payment.approved" {
		t.Errorf("audits = %+v", m.audits)
	}
}

// Two pending payments that each fit cannot both be approved: the second is refused at approval
// and stays pending.
func TestApprovalRechecksWhatIsOwed(t *testing.T) {
	now := dec4
	m, svc := seeded(&now)
	ctx := context.Background()
	a, _ := svc.RequestPayment(ctx, pay("v1", 10_000))
	b, err := svc.RequestPayment(ctx, pay("v1", 10_000))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Approve(ctx, a.ID, "staff-b"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Approve(ctx, b.ID, "staff-b"); code(err) != "INSUFFICIENT_BALANCE" {
		t.Fatalf("second approval: %v", err)
	}
	if m.reqs[b.ID].Status != payable.StatusPending || m.payable("v1", nov).Paid != 10_000 {
		t.Errorf("refused approval changed something: %+v %+v", m.reqs[b.ID], m.payable("v1", nov))
	}
}

func TestRefundGivesBackOnlyWhatWasPaid(t *testing.T) {
	now := dec4
	m, svc := seeded(&now)
	ctx := context.Background()
	refund := pay("v1", 1)
	refund.Kind = payable.KindRefund
	if _, err := svc.RequestPayment(ctx, refund); code(err) != "INSUFFICIENT_BALANCE" {
		t.Fatalf("refund with nothing paid: %v", err)
	}
	p, _ := svc.RequestPayment(ctx, pay("v1", 15_000))
	if _, err := svc.Approve(ctx, p.ID, "staff-b"); err != nil {
		t.Fatal(err)
	}
	refund.AmountLAK = 15_000
	r, err := svc.RequestPayment(ctx, refund)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Approve(ctx, r.ID, "staff-b"); err != nil {
		t.Fatal(err)
	}
	if got := m.payable("v1", nov); got.Available() != 17_500 || got.Returnable() != 0 {
		t.Errorf("after the refund the statement is owed again: %+v", got)
	}
}

func TestRejectWithdrawAndExpire(t *testing.T) {
	now := dec4
	m, svc := seeded(&now)
	ctx := context.Background()
	a, _ := svc.RequestPayment(ctx, pay("v1", 100))
	if r, err := svc.Reject(ctx, a.ID, "staff-a", "typo in amount"); err != nil || r.Status != payable.StatusWithdrawn {
		t.Fatalf("withdraw: %+v %v", r, err)
	}
	b, _ := svc.RequestPayment(ctx, pay("v1", 100))
	if r, err := svc.Reject(ctx, b.ID, "staff-b", "wrong bank ref"); err != nil || r.Status != payable.StatusRejected {
		t.Fatalf("reject: %+v %v", r, err)
	}
	if _, err := svc.Approve(ctx, b.ID, "staff-c"); code(err) != "ALREADY_DECIDED" {
		t.Errorf("approve rejected: %v", err)
	}
	c, _ := svc.RequestPayment(ctx, pay("v1", 100))
	now = now.Add(payable.RequestTTL)
	if _, err := svc.Approve(ctx, c.ID, "staff-b"); code(err) != "VENDOR_PAYMENT_EXPIRED" {
		t.Fatalf("expired approve: %v", err)
	}
	if r := m.reqs[c.ID]; r.Status != payable.StatusExpired || r.DecidedBy != payable.SystemActor {
		t.Errorf("stored as %+v", r)
	}
	d, _ := svc.RequestPayment(ctx, pay("v1", 100))
	now = now.Add(payable.RequestTTL + time.Second)
	if _, err := svc.List(ctx, payable.Filter{}); err != nil || m.reqs[d.ID].Status != payable.StatusExpired {
		t.Errorf("list expires stale: %v %+v", err, m.reqs[d.ID])
	}
	for _, e := range m.entries {
		if e.Kind != payable.EntryOwed {
			t.Errorf("a line was written: %+v", e)
		}
	}
	if _, err := svc.List(ctx, payable.Filter{Status: "open"}); code(err) != "VALIDATION_ERROR" {
		t.Errorf("bad status filter: %v", err)
	}
}

// TestDisputeHoldsItsLine: an open dispute on a voucher keeps its share out of what may be paid;
// closing it releases it. A voucher of another month or vendor is refused.
func TestDisputeHoldsItsLine(t *testing.T) {
	now := dec4
	m, svc := seeded(&now)
	ctx := context.Background()
	two := int64(2)
	d, err := svc.OpenDispute(ctx, payable.NewDispute{VendorID: "v1", Month: "2026-11", VoucherID: &two, Reason: "vendor says bill was lower", OpenedBy: "staff-a"})
	if err != nil || d.HeldLAK != 5_000 || d.Status != payable.DisputeOpen {
		t.Fatalf("open: %+v %v", d, err)
	}
	if _, err := svc.OpenDispute(ctx, payable.NewDispute{VendorID: "v1", Month: "2026-11", VoucherID: &two, Reason: "same voucher again", OpenedBy: "staff-a"}); code(err) != "DISPUTE_OPEN" {
		t.Errorf("second open dispute: %v", err)
	}
	for _, id := range []int64{3, 5, 99} { // other vendor, December, unknown
		if _, err := svc.OpenDispute(ctx, payable.NewDispute{VendorID: "v1", Month: "2026-11", VoucherID: &id, Reason: "not this line", OpenedBy: "staff-a"}); code(err) != "VALIDATION_ERROR" {
			t.Errorf("voucher %d: %v", id, err)
		}
	}
	if _, err := svc.RequestPayment(ctx, pay("v1", 12_501)); code(err) != "INSUFFICIENT_BALANCE" {
		t.Errorf("payment over the held line: %v", err)
	}
	if _, err := svc.RequestPayment(ctx, pay("v1", 12_500)); err != nil {
		t.Errorf("payment of the rest: %v", err)
	}
	note, err := svc.OpenDispute(ctx, payable.NewDispute{VendorID: "v1", Month: "2026-11", Reason: "a voucher is missing", OpenedBy: "staff-a"})
	if err != nil || note.HeldLAK != 0 {
		t.Errorf("note: %+v %v", note, err)
	}
	if _, err := svc.CloseDispute(ctx, d.ID, "staff-a", "bill checked, statement right"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CloseDispute(ctx, d.ID, "staff-a", "again and again"); code(err) != "DISPUTE_CLOSED" {
		t.Errorf("close twice: %v", err)
	}
	if got := m.payable("v1", nov); got.Held != 0 || got.Available() != 17_500 {
		t.Errorf("after close: %+v", got)
	}
	if _, err := svc.OpenDispute(ctx, payable.NewDispute{VendorID: "v1", Month: "2026-12", Reason: "december not over", OpenedBy: "staff-a"}); code(err) != "MONTH_NOT_FINISHED" {
		t.Errorf("running month: %v", err)
	}
}

// TestPostOwedIsIdempotent: running the catch-up again (any batch size) never posts a voucher twice.
func TestPostOwedIsIdempotent(t *testing.T) {
	now := dec4
	m, svc := seeded(&now)
	ctx := context.Background()
	n, err := svc.PostOwed(ctx, 2)
	if err != nil || n != 5 {
		t.Fatalf("first run posted %d, %v", n, err)
	}
	if n, err := svc.PostOwed(ctx, 1000); err != nil || n != 0 {
		t.Fatalf("second run posted %d, %v", n, err)
	}
	var total int64
	for _, e := range m.entries {
		total += e.AmountLAK
	}
	if total != 10_000+5_000+7_000+2_500+9_999 {
		t.Errorf("owed total %d", total)
	}
	if _, err := svc.PostOwed(ctx, 0); err == nil {
		t.Error("batch 0 accepted")
	}
}

func TestStatementAddsUp(t *testing.T) {
	now := dec4
	_, svc := seeded(&now)
	ctx := context.Background()
	if _, err := svc.Statement(ctx, "v1", "2026-12"); code(err) != "MONTH_NOT_FINISHED" {
		t.Errorf("running month: %v", err)
	}
	if _, err := svc.Statement(ctx, "ghost", "2026-11"); code(err) != "NOT_FOUND" {
		t.Errorf("unknown vendor: %v", err)
	}
	r, _ := svc.RequestPayment(ctx, pay("v1", 17_500))
	if _, err := svc.Approve(ctx, r.ID, "staff-b"); err != nil {
		t.Fatal(err)
	}
	now = time.Date(2027, 1, 5, 3, 0, 0, 0, time.UTC)
	nov, err := svc.Statement(ctx, "v1", "2026-11")
	if err != nil {
		t.Fatal(err)
	}
	if nov.OpeningLAK != 0 || nov.OwedLAK != 17_500 || nov.OwedLines != 3 || nov.PaidLAK != 0 || nov.ClosingLAK != 17_500 ||
		nov.DifferenceLAK != 0 || nov.PayableNowLAK != 0 || !nov.Ready || nov.ReadyOn != "2026-12-03" || nov.DisputesBy != "2026-12-07" || nov.PayBy != "2026-12-10" {
		t.Errorf("november: %+v", nov)
	}
	decSt, err := svc.Statement(ctx, "v1", "2026-12")
	if err != nil {
		t.Fatal(err)
	}
	// December: November's 17,500 carried in, its payment (approved 4 Dec) out, December's voucher in.
	if decSt.OpeningLAK != 17_500 || decSt.PaidLAK != -17_500 || decSt.OwedLAK != 9_999 || decSt.ClosingLAK != 9_999 || decSt.DifferenceLAK != 0 ||
		decSt.PayableNowLAK != 9_999 || !decSt.Ready {
		t.Errorf("december: %+v", decSt)
	}
	csv := string(decSt.CSV())
	for _, want := range []string{"section,line,detail,lak\n", "summary,closing,,9999\n", "summary,paid,,-17500\n", "statement,pay_by,2027-01-10,\n"} {
		if !strings.Contains(csv, want) {
			t.Errorf("csv lacks %q:\n%s", want, csv)
		}
	}
}

func TestReconcileCheck(t *testing.T) {
	ok := payable.Check{OwedTotal: 100, RedeemedShare: 130, UnpostedShare: 30}
	if !ok.OK() {
		t.Error("recent unposted vouchers are fine")
	}
	for name, c := range map[string]payable.Check{
		"stale":    {OwedTotal: 100, RedeemedShare: 130, UnpostedShare: 30, StaleUnposted: 1},
		"sum":      {OwedTotal: 101, RedeemedShare: 130, UnpostedShare: 30},
		"owed":     {OwedMismatches: 1},
		"payments": {PaymentMismatches: 1},
		"negative": {NegativeVendors: 1},
	} {
		if c.OK() {
			t.Errorf("%s: OK", name)
		}
	}
}

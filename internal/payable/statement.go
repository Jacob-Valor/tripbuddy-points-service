package payable

import (
	"bytes"
	"context"
	"encoding/csv"
	"strconv"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
)

// Line is one redeemed voucher on a statement: its copied share is what TripBuddy owes.
type Line struct {
	VoucherID     int64     `json:"voucher_id"`
	RewardID      string    `json:"reward_id"`
	ReceivedAt    time.Time `json:"received_at"`
	BillAmountLAK int64     `json:"bill_amount_lak"`
	FaceValueLAK  int64     `json:"face_value_lak"`
	ShareLAK      int64     `json:"share_lak"`
	FundedBy      string    `json:"funded_by"`
	OpenDispute   string    `json:"open_dispute,omitempty"` // the dispute holding the line
}

// StatementData is what the repository reads for one vendor and month, in one snapshot.
type StatementData struct {
	Opening, Owed, Paid, Refunded, Closing int64 // signed as on the account: paid −
	OwedLines                              int
	Lines                                  []Line
	Disputes                               []Dispute // opened on this month
	Payments                               []Request // requests naming this month
	UnpostedVouchers                       int       // redeemed in the month, no owed line yet
	UnpostedLAK                            int64
	Payable                                Payable // through this month, as of now
}

// Statement is a vendor's statement for one Lao month (Spec §5.2): integers, adding up
// (closing = opening + owed + paid + refunded; paid is negative).
type Statement struct {
	VendorID         string    `json:"vendor_id"`
	Month            string    `json:"month"`
	From             time.Time `json:"from"`
	To               time.Time `json:"to"`
	ReadyOn          string    `json:"ready_on"`    // Lao date
	DisputesBy       string    `json:"disputes_by"` // Lao date, last day
	PayBy            string    `json:"pay_by"`      // Lao date, last day
	Ready            bool      `json:"ready"`       // now is on or after ready_on: Finance may pay it
	OpeningLAK       int64     `json:"opening_lak"`
	OwedLAK          int64     `json:"owed_lak"`
	OwedLines        int       `json:"owed_lines"`
	PaidLAK          int64     `json:"paid_lak"`
	RefundedLAK      int64     `json:"refunded_lak"`
	ClosingLAK       int64     `json:"closing_lak"`
	DifferenceLAK    int64     `json:"difference_lak"`  // must be 0
	HeldLAK          int64     `json:"held_lak"`        // open disputes on this and earlier months, now
	PayableNowLAK    int64     `json:"payable_now_lak"` // what a payment for this month may take now
	UnpostedVouchers int       `json:"unposted_vouchers"`
	UnpostedLAK      int64     `json:"unposted_lak"`
	Lines            []Line    `json:"lines"`
	Disputes         []Dispute `json:"disputes"`
	Payments         []Request `json:"payments"`
}

const laoDate = "2006-01-02"

// BuildStatement lays out d for vendor's month as of now.
func BuildStatement(vendor string, month time.Time, d StatementData, now time.Time) Statement {
	from, to := earn.LaoMonthBounds(month)
	cal := CalendarOf(month)
	st := Statement{
		VendorID: vendor, Month: FormatMonth(month), From: from, To: to,
		ReadyOn:    cal.ReadyOn.In(earn.Lao).Format(laoDate),
		DisputesBy: cal.DisputesBy.Add(-time.Second).In(earn.Lao).Format(laoDate),
		PayBy:      cal.PayBy.Add(-time.Second).In(earn.Lao).Format(laoDate),
		Ready:      !now.Before(cal.ReadyOn),
		OpeningLAK: d.Opening, OwedLAK: d.Owed, OwedLines: d.OwedLines, PaidLAK: d.Paid, RefundedLAK: d.Refunded,
		ClosingLAK: d.Closing, HeldLAK: d.Payable.Held, PayableNowLAK: d.Payable.Available(),
		UnpostedVouchers: d.UnpostedVouchers, UnpostedLAK: d.UnpostedLAK,
		Lines: d.Lines, Disputes: d.Disputes, Payments: d.Payments,
	}
	st.DifferenceLAK = st.ClosingLAK - (st.OpeningLAK + st.OwedLAK + st.PaidLAK + st.RefundedLAK)
	if st.Lines == nil {
		st.Lines = []Line{}
	}
	if st.Disputes == nil {
		st.Disputes = []Dispute{}
	}
	if st.Payments == nil {
		st.Payments = []Request{}
	}
	return st
}

// IsLate: a dispute opened after the statement's disputes_by day.
func IsLate(month, openedAt time.Time) bool { return !openedAt.Before(CalendarOf(month).DisputesBy) }

// Statement is vendor's statement for month (YYYY-MM). A month is served from StatementGrace after
// it ended in Lao time; it is marked ready from the [3rd] of the next month.
func (s *Service) Statement(ctx context.Context, vendor, month string) (Statement, error) {
	if err := validVendor(vendor); err != nil {
		return Statement{}, err
	}
	m, err := ParseMonth(month)
	if err != nil {
		return Statement{}, err
	}
	now := s.now().UTC()
	if !finished(m, now) {
		return Statement{}, errMonthNotFinished
	}
	ok, err := s.repo.Exists(ctx, vendor)
	if err != nil {
		return Statement{}, err
	}
	if !ok {
		return Statement{}, errVendorNotFound
	}
	if err := s.expireStale(ctx); err != nil {
		return Statement{}, err
	}
	d, err := s.repo.StatementData(ctx, vendor, m)
	if err != nil {
		return Statement{}, err
	}
	return BuildStatement(vendor, m, d, now), nil
}

// CSV is the statement Finance sends the vendor: section,line,detail,lak (like the monthly
// report, one LAK column, integers).
func (st Statement) CSV() []byte {
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	lak := func(v int64) string { return strconv.FormatInt(v, 10) }
	_ = w.Write([]string{"section", "line", "detail", "lak"})
	rows := [][]string{
		{"statement", "vendor_id", st.VendorID, ""},
		{"statement", "month", st.Month, ""},
		{"statement", "ready_on", st.ReadyOn, ""},
		{"statement", "disputes_by", st.DisputesBy, ""},
		{"statement", "pay_by", st.PayBy, ""},
		{"summary", "opening", "", lak(st.OpeningLAK)},
		{"summary", "owed", strconv.Itoa(st.OwedLines) + " vouchers", lak(st.OwedLAK)},
		{"summary", "paid", "", lak(st.PaidLAK)},
		{"summary", "refunded", "", lak(st.RefundedLAK)},
		{"summary", "closing", "", lak(st.ClosingLAK)},
		{"summary", "difference", "", lak(st.DifferenceLAK)},
		{"summary", "held_in_dispute", "", lak(st.HeldLAK)},
		{"summary", "payable_now", "", lak(st.PayableNowLAK)},
		{"check", "unposted_vouchers", strconv.Itoa(st.UnpostedVouchers), lak(st.UnpostedLAK)},
	}
	for _, r := range rows {
		_ = w.Write(r)
	}
	for _, l := range st.Lines {
		detail := l.ReceivedAt.UTC().Format(time.RFC3339) + " reward " + l.RewardID
		if l.OpenDispute != "" {
			detail += " disputed " + l.OpenDispute
		}
		_ = w.Write([]string{"voucher", strconv.FormatInt(l.VoucherID, 10), detail, lak(l.ShareLAK)})
	}
	for _, d := range st.Disputes {
		_ = w.Write([]string{"dispute", d.ID, d.Status, lak(d.HeldLAK)})
	}
	for _, p := range st.Payments {
		_ = w.Write([]string{"payment", p.ID, p.Kind + " " + p.Status + " " + p.BankReference, lak(p.AmountLAK)})
	}
	w.Flush()
	return b.Bytes()
}

// Check is cmd/reconcile's vendor payable check.
type Check struct {
	OwedTotal         int64 // sum of the owed lines
	RedeemedShare     int64 // sum of every redeemed voucher's share
	UnpostedShare     int64 // share of redeemed vouchers with no owed line yet
	StaleUnposted     int   // redeemed before the posting window and still not posted
	OwedMismatches    int   // owed lines that disagree with their voucher
	PaymentMismatches int   // approved requests without exactly their line, or lines without one
	NegativeVendors   int
}

// OK: the owed lines are exactly the redeemed vouchers' shares (allowing the ones redeemed inside
// the posting window), and every payment line is an approved request's.
func (c Check) OK() bool {
	return c.OwedTotal+c.UnpostedShare == c.RedeemedShare && c.StaleUnposted == 0 && c.OwedMismatches == 0 &&
		c.PaymentMismatches == 0 && c.NegativeVendors == 0
}

// PostingWindow is how long a redeemed voucher may wait for its owed line before reconcile fails:
// cmd/payables runs hourly, [2 h] leaves one missed run.
const PostingWindow = 2 * time.Hour

// Checker reads the check; payable/pgrepo implements it.
type Checker interface {
	Check(ctx context.Context, postedBy time.Time) (Check, error)
}

func Reconcile(ctx context.Context, c Checker, now time.Time) (Check, error) {
	return c.Check(ctx, now.Add(-PostingWindow))
}

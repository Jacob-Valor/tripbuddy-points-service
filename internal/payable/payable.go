// Package payable is the vendor payable (intent 0026, Spec §5.2, §6, B.3; Decisions #21): one LAK
// account per vendor around the points ledger. Each redeemed voucher makes its copied
// tripbuddy_share_lak owed to the vendor (one owed line per voucher, keyed by its id); a payment or
// a refund of one needs a second person; a vendor's dispute holds the line it names. Never points:
// the account is LAK and nothing here touches a wallet.
package payable

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/audit"
	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// Request kinds (the vendor_payment_requests.kind CHECK).
const (
	KindPayment = "payment" // TripBuddy paid the vendor: the paid line takes it off what is owed
	KindRefund  = "refund"  // a payment came back (returned transfer, paid twice): owed again
)

var Kinds = []string{KindPayment, KindRefund}

// Request statuses: the issue log's (Spec Appendix A expiry, T23 withdraw).
const (
	StatusPending   = "pending"
	StatusApproved  = "approved"
	StatusRejected  = "rejected"
	StatusExpired   = "expired"
	StatusWithdrawn = "withdrawn"
)

var Statuses = []string{StatusPending, StatusApproved, StatusRejected, StatusExpired, StatusWithdrawn}

// Entry kinds of a vendor's LAK account (the vendor_payable_entries.kind CHECK).
const (
	EntryOwed     = "owed"
	EntryPaid     = "paid"
	EntryRefunded = "refunded"
)

var EntryKinds = []string{EntryOwed, EntryPaid, EntryRefunded}

// Dispute statuses (the vendor_disputes.status CHECK).
const (
	DisputeOpen   = "open"
	DisputeClosed = "closed"
)

var DisputeStatuses = []string{DisputeOpen, DisputeClosed}

// Statement calendar, Spec §5.2: the statement of a Lao month is ready on the [3rd] of the next,
// mistakes are reported by the [7th] and it is paid by the [10th].
const (
	ReadyDay    = 3
	DisputesDay = 7
	PayByDay    = 10
)

const (
	// RequestTTL: a request still pending this long after it was made expires, like adjustments
	// and the issue log (Spec Appendix A, §6 "Pending requests expire after [72 h]").
	RequestTTL    = 72 * time.Hour
	SystemActor   = "system"
	ExpiredReason = "not decided within 72 h"
	// MaxAmountLAK caps one request (the CHECK says the same): far above any vendor month.
	MaxAmountLAK = 10_000_000_000
	// MaxBankReference is the longest bank reference stored (CHECK).
	MaxBankReference = 128
	// StatementGrace: a month's statement waits this long after the month ended in Lao time, as
	// the sponsor statement and the month close do.
	StatementGrace = 15 * time.Minute

	DefaultListLimit = 50
	MaxListLimit     = 200
)

// VendorIDPattern is a vendor id: the kill switch redeem.vendor.<id> grammar (migration 00021) and
// the vendor account key vendor:<id> (migration 00061).
const VendorIDPattern = `^[A-Za-z0-9_-]{1,64}$`

var vendorID = regexp.MustCompile(VendorIDPattern)

// AccountID is the point_accounts key of a vendor's LAK account.
func AccountID(vendor string) string { return "vendor:" + vendor }

// VendorOf is the vendor id of an account key.
func VendorOf(account string) string { return strings.TrimPrefix(account, "vendor:") }

// Request is one vendor_payment_requests row. AmountLAK is always > 0; the kind gives its sign on
// the account.
type Request struct {
	ID             string     `json:"id"`
	Kind           string     `json:"kind"`
	VendorID       string     `json:"vendor_id"`
	Month          string     `json:"month"` // YYYY-MM, the statement it belongs to
	AmountLAK      int64      `json:"amount_lak"`
	BankReference  string     `json:"bank_reference"`
	Reason         string     `json:"reason"`
	RequestedBy    string     `json:"requested_by"`
	CreatedAt      time.Time  `json:"created_at"`
	Status         string     `json:"status"`
	DecidedBy      string     `json:"decided_by,omitempty"`
	DecidedAt      *time.Time `json:"decided_at,omitempty"`
	DecisionReason string     `json:"decision_reason,omitempty"`
}

// ExpiresAt is the instant a request still pending stops being decidable.
func (r Request) ExpiresAt() time.Time { return r.CreatedAt.Add(RequestTTL) }

// NewRequest is what staff ask for.
type NewRequest struct {
	Kind          string
	VendorID      string
	Month         string
	AmountLAK     int64
	BankReference string
	Reason        string
	RequestedBy   string
}

// Entry is a paid or refunded line written when a request is approved.
type Entry struct {
	VendorID  string
	Kind      string
	AmountLAK int64     // signed: paid −, refunded +
	LaoMonth  time.Time // first day of the Lao month of CreatedAt
	RequestID string
	CreatedAt time.Time
}

// Payable is what a vendor may be paid against the statements up to one month.
type Payable struct {
	OwedThrough int64 // owed lines of that month and before
	Paid        int64 // every payment, positive
	Refunded    int64 // payments that came back
	Balance     int64 // all lines: what the vendor is owed now
	Held        int64 // lines open disputes hold, up to that month
}

// Available is what a new payment may take: never more than the vendor is owed, held lines excluded.
func (p Payable) Available() int64 { return p.OwedThrough - p.Held - p.Paid + p.Refunded }

// Returnable is what a refund may give back: payments not yet refunded.
func (p Payable) Returnable() int64 { return p.Paid - p.Refunded }

// Dispute is a vendor's reported mistake on a statement.
type Dispute struct {
	ID         string     `json:"id"`
	VendorID   string     `json:"vendor_id"`
	Month      string     `json:"month"`
	VoucherID  *int64     `json:"voucher_id,omitempty"`
	HeldLAK    int64      `json:"held_lak"`
	Reason     string     `json:"reason"`
	OpenedBy   string     `json:"opened_by"`
	OpenedAt   time.Time  `json:"opened_at"`
	Late       bool       `json:"late"` // opened after the statement's disputes_by day
	Status     string     `json:"status"`
	ClosedBy   string     `json:"closed_by,omitempty"`
	ClosedAt   *time.Time `json:"closed_at,omitempty"`
	Resolution string     `json:"resolution,omitempty"`
}

type NewDispute struct {
	VendorID  string
	Month     string
	VoucherID *int64
	Reason    string
	OpenedBy  string
}

// OwedLine is the owed line of one voucher.
type OwedLine struct {
	VendorID  string
	LaoMonth  time.Time
	AmountLAK int64
}

// Vendor is one vendor account with its totals (all time) and what waits on it.
type Vendor struct {
	VendorID        string `json:"vendor_id"`
	AccountID       string `json:"account_id"`
	BalanceLAK      int64  `json:"balance_lak"`
	OwedLAK         int64  `json:"owed_lak"`
	PaidLAK         int64  `json:"paid_lak"`
	RefundedLAK     int64  `json:"refunded_lak"`
	HeldLAK         int64  `json:"held_lak"`
	OpenDisputes    int    `json:"open_disputes"`
	PendingPayments int    `json:"pending_payments"`
	PendingLAK      int64  `json:"pending_lak"`
	LastOwedMonth   string `json:"last_owed_month,omitempty"`
}

type Filter struct {
	Status   string
	VendorID string
	Month    string
	Limit    int
}

// Tx is one database transaction: requests, disputes, entries and audit rows commit together.
type Tx interface {
	// LockVendor serialises the writes that change what vendor may be paid; false when the vendor
	// has no account (no voucher of theirs was ever posted).
	LockVendor(ctx context.Context, vendor string) (bool, error)
	// PostOwed posts the owed lines of vendor's redeemed vouchers not yet posted.
	PostOwed(ctx context.Context, vendor string, now time.Time) (int, error)
	Payable(ctx context.Context, vendor string, month time.Time) (Payable, error)
	Insert(ctx context.Context, r Request) (Request, error)
	Lock(ctx context.Context, id string) (Request, bool, error)
	Decide(ctx context.Context, r Request) (Request, error)
	Expire(ctx context.Context, now time.Time, ttl time.Duration, reason string) ([]Request, error)
	AppendEntry(ctx context.Context, e Entry) error
	OwedLine(ctx context.Context, voucherID int64) (OwedLine, bool, error)
	// InsertDispute answers ErrDisputeOpen when the voucher already has an open dispute.
	InsertDispute(ctx context.Context, d Dispute) (Dispute, error)
	LockDispute(ctx context.Context, id string) (Dispute, bool, error)
	CloseDispute(ctx context.Context, d Dispute) (Dispute, error)
	Audit(ctx context.Context, e audit.Entry) error
}

// Repo is the storage port; internal/payable/pgrepo implements it.
type Repo interface {
	Vendors(ctx context.Context) ([]Vendor, error)
	// Exists: the vendor has an account or a redeemed voucher (its lines may wait for posting).
	Exists(ctx context.Context, vendor string) (bool, error)
	Get(ctx context.Context, id string) (Request, bool, error)
	List(ctx context.Context, f Filter) ([]Request, error)
	Disputes(ctx context.Context, f Filter) ([]Dispute, error)
	// StatementData reads one vendor's month in one snapshot.
	StatementData(ctx context.Context, vendor string, month time.Time) (StatementData, error)
	// PostOwed posts up to limit owed lines of any vendor in one transaction; the number posted.
	PostOwed(ctx context.Context, now time.Time, limit int) (int, error)
	InTx(ctx context.Context, fn func(tx Tx) error) error
}

// PayoutSwitch is the kill switch that stops vendor payments (ops/kill-switches.md). Refunds (money
// that came back) are not payouts and go on while it is off.
const PayoutSwitch = "payout.all"

// Switches is the kill switch port (internal/killswitch/pgrepo implements it): which of keys are
// switched off. A key with no row is on.
type Switches interface {
	Off(ctx context.Context, keys ...string) ([]string, error)
}

type Service struct {
	repo     Repo
	switches Switches
	now      func() time.Time
}

func NewService(repo Repo, switches Switches, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{repo: repo, switches: switches, now: now}
}

// ErrDisputeOpen: the voucher already has an open dispute.
var ErrDisputeOpen = apperr.New(apperr.Conflict, "DISPUTE_OPEN", "this voucher already has an open dispute")

var (
	errNotFound         = apperr.New(apperr.NotFound, "NOT_FOUND", "vendor payment request not found")
	errVendorNotFound   = apperr.New(apperr.NotFound, "NOT_FOUND", "vendor has no payable account: none of its vouchers was redeemed")
	errDisputeNotFound  = apperr.New(apperr.NotFound, "NOT_FOUND", "vendor dispute not found")
	errDecided          = apperr.New(apperr.Conflict, "ALREADY_DECIDED", "this vendor payment request was already decided")
	errExpired          = apperr.New(apperr.Conflict, "VENDOR_PAYMENT_EXPIRED", "this vendor payment request expired: nobody decided it within 72 h")
	errDisputeClosed    = apperr.New(apperr.Conflict, "DISPUTE_CLOSED", "this vendor dispute is already closed")
	errSameApprover     = apperr.New(apperr.Forbidden, "SAME_APPROVER", "a second person must approve this vendor payment request")
	errPayoutPaused     = apperr.New(apperr.Conflict, "PAYOUT_PAUSED", "vendor payments are switched off (kill switch payout.all); a pending request stays pending")
	errAbovePayable     = apperr.New(apperr.Invalid, "INSUFFICIENT_BALANCE", "the vendor is owed less than this payment on the statements up to its month (disputed lines excluded); the request stays pending")
	errAboveReturnable  = apperr.New(apperr.Invalid, "INSUFFICIENT_BALANCE", "a refund cannot give back more than was paid to this vendor and not yet refunded")
	errMonthNotFinished = apperr.New(apperr.Invalid, "MONTH_NOT_FINISHED", "The month has not ended in Lao time (plus a 15 minute grace)")
	errNotReady         = apperr.New(apperr.Invalid, "STATEMENT_NOT_READY", "a payment waits for the statement: it is ready on the 3rd of the next Lao month")
	errNotALine         = apperr.Validation("voucher_id is not an owed line of this vendor's statement for that month")
	errApproverRequired = apperr.Validation("approver is required")
)

// ParseMonth reads YYYY-MM as the first day of that month (UTC date).
func ParseMonth(s string) (time.Time, error) {
	m, err := time.Parse("2006-01", s)
	if err != nil {
		return time.Time{}, apperr.Validation("month must be YYYY-MM")
	}
	return m, nil
}

// FormatMonth is the YYYY-MM of a month's first day.
func FormatMonth(m time.Time) string { return m.Format("2006-01") }

// LaoMonth is the first day of the Lao month t falls in, as a UTC date.
func LaoMonth(t time.Time) time.Time {
	y, m, _ := t.In(earn.Lao).Date()
	return time.Date(y, m, 1, 0, 0, 0, 0, time.UTC)
}

// Calendar is the Spec §5.2 dates of a month's statement, as Lao dates.
type Calendar struct {
	ReadyOn    time.Time // first instant of the [3rd] of the next Lao month
	DisputesBy time.Time // first instant after the [7th]
	PayBy      time.Time // first instant after the [10th]
}

func CalendarOf(month time.Time) Calendar {
	next := time.Date(month.Year(), month.Month()+1, 1, 0, 0, 0, 0, earn.Lao)
	return Calendar{
		ReadyOn:    next.AddDate(0, 0, ReadyDay-1).UTC(),
		DisputesBy: next.AddDate(0, 0, DisputesDay).UTC(),
		PayBy:      next.AddDate(0, 0, PayByDay).UTC(),
	}
}

func validVendor(v string) error {
	if !vendorID.MatchString(v) {
		return apperr.Validation("vendor id must be 1-64 of A-Z, a-z, 0-9, _ and -")
	}
	return nil
}

// finished: the month ended in Lao time at least StatementGrace before now.
func finished(month, now time.Time) bool {
	_, end := earn.LaoMonthBounds(month)
	return !now.Before(end.Add(StatementGrace))
}

// Prepare checks n against the rules that need no database and returns the row it stores.
func Prepare(n NewRequest, now time.Time) (Request, error) {
	if err := audit.ValidReason(n.Reason); err != nil {
		return Request{}, err
	}
	if err := validVendor(n.VendorID); err != nil {
		return Request{}, err
	}
	month, err := ParseMonth(n.Month)
	if err != nil {
		return Request{}, err
	}
	ref := strings.TrimSpace(n.BankReference)
	switch {
	case n.RequestedBy == "":
		return Request{}, apperr.Validation("requester is required")
	case n.Kind != KindPayment && n.Kind != KindRefund:
		return Request{}, apperr.Validation("kind must be one of " + strings.Join(Kinds, ", "))
	case n.AmountLAK <= 0 || n.AmountLAK > MaxAmountLAK:
		return Request{}, apperr.Validation(fmt.Sprintf("amount_lak must be a whole number of LAK from 1 to %d", int64(MaxAmountLAK)))
	case ref == "" || len([]rune(ref)) > MaxBankReference:
		return Request{}, apperr.Validation("bank_reference is required (the transfer's reference, at most 128 characters)")
	case !finished(month, now):
		return Request{}, errMonthNotFinished
	case n.Kind == KindPayment && now.Before(CalendarOf(month).ReadyOn):
		return Request{}, errNotReady
	}
	return Request{Kind: n.Kind, VendorID: n.VendorID, Month: FormatMonth(month), AmountLAK: n.AmountLAK, BankReference: ref,
		Reason: strings.TrimSpace(n.Reason), RequestedBy: n.RequestedBy, CreatedAt: now.UTC(), Status: StatusPending}, nil
}

// check refuses r when the vendor's account cannot take it: a payment above what may be paid up to
// its month, a refund above what was paid and not yet refunded.
func check(r Request, p Payable) error {
	if r.Kind == KindPayment && r.AmountLAK > p.Available() {
		return errAbovePayable
	}
	if r.Kind == KindRefund && r.AmountLAK > p.Returnable() {
		return errAboveReturnable
	}
	return nil
}

// payoutOff reads the payout.all switch before the transaction, as the ledger reads its switches: a
// change applies to the calls that start after it commits.
func (s *Service) payoutOff(ctx context.Context) (bool, error) {
	off, err := s.switches.Off(ctx, PayoutSwitch)
	return len(off) > 0, err
}

// RequestPayment records a pending payment or refund. Nothing is paid until a second person
// approves it; the amount is checked now (early answer) and again at approval. While payout.all is
// off a payment is refused (PAYOUT_PAUSED); a refund is still recorded.
func (s *Service) RequestPayment(ctx context.Context, n NewRequest) (Request, error) {
	r, err := Prepare(n, s.now())
	if err != nil {
		return Request{}, err
	}
	if r.Kind == KindPayment {
		paused, err := s.payoutOff(ctx)
		if err != nil {
			return Request{}, err
		}
		if paused {
			return Request{}, errPayoutPaused
		}
	}
	month, _ := ParseMonth(r.Month)
	var out Request
	err = s.repo.InTx(ctx, func(tx Tx) error {
		// Posting first also adds the vendor's account when cmd/payables has not run since its
		// first redeem.
		if _, err := tx.PostOwed(ctx, r.VendorID, r.CreatedAt); err != nil {
			return err
		}
		ok, err := tx.LockVendor(ctx, r.VendorID)
		if err != nil {
			return err
		}
		if !ok {
			return errVendorNotFound
		}
		p, err := tx.Payable(ctx, r.VendorID, month)
		if err != nil {
			return err
		}
		if err := check(r, p); err != nil {
			return err
		}
		if out, err = tx.Insert(ctx, r); err != nil {
			return err
		}
		return tx.Audit(ctx, requestEntry(out, out.RequestedBy, "vendor_payment.requested", out.Reason, nil, out.CreatedAt))
	})
	return out, err
}

// Approve writes the paid or refunded line of a pending request, in one transaction with its
// decision and audit row; never by its requester. Owed lines of the vendor are posted first, so the
// check sees every redeemed voucher. A retried approval returns the approved request and writes
// nothing again. While payout.all is off a payment is refused (PAYOUT_PAUSED) and stays pending.
func (s *Service) Approve(ctx context.Context, id, approver string) (Request, error) {
	if approver == "" {
		return Request{}, errApproverRequired
	}
	paused, err := s.payoutOff(ctx)
	if err != nil {
		return Request{}, err
	}
	now := s.now().UTC()
	return s.decide(ctx, id, now, true, func(tx Tx, r Request) (Request, error) {
		if approver == r.RequestedBy {
			return Request{}, errSameApprover
		}
		if paused && r.Kind == KindPayment {
			return Request{}, errPayoutPaused
		}
		if _, err := tx.PostOwed(ctx, r.VendorID, now); err != nil {
			return Request{}, err
		}
		if _, err := tx.LockVendor(ctx, r.VendorID); err != nil {
			return Request{}, err
		}
		month, err := ParseMonth(r.Month)
		if err != nil {
			return Request{}, err
		}
		p, err := tx.Payable(ctx, r.VendorID, month)
		if err != nil {
			return Request{}, err
		}
		if err := check(r, p); err != nil {
			return Request{}, err
		}
		e := Entry{VendorID: r.VendorID, Kind: EntryPaid, AmountLAK: -r.AmountLAK, LaoMonth: LaoMonth(now), RequestID: r.ID, CreatedAt: now}
		if r.Kind == KindRefund {
			e.Kind, e.AmountLAK = EntryRefunded, r.AmountLAK
		}
		if err := tx.AppendEntry(ctx, e); err != nil {
			return Request{}, err
		}
		before := r
		r.Status, r.DecidedBy, r.DecidedAt = StatusApproved, approver, &now
		if r, err = tx.Decide(ctx, r); err != nil {
			return Request{}, err
		}
		return r, tx.Audit(ctx, requestEntry(r, approver, "vendor_payment.approved", r.Reason, &before, now))
	})
}

// Reject closes a pending request without writing a line. Closed by its own requester it is
// withdrawn, by anyone else rejected.
func (s *Service) Reject(ctx context.Context, id, actor, reason string) (Request, error) {
	if err := audit.ValidReason(reason); err != nil {
		return Request{}, err
	}
	if actor == "" {
		return Request{}, errApproverRequired
	}
	now := s.now().UTC()
	return s.decide(ctx, id, now, false, func(tx Tx, r Request) (Request, error) {
		status, action := StatusRejected, "vendor_payment.rejected"
		if actor == r.RequestedBy {
			status, action = StatusWithdrawn, "vendor_payment.withdrawn"
		}
		before := r
		r.Status, r.DecidedBy, r.DecidedAt, r.DecisionReason = status, actor, &now, strings.TrimSpace(reason)
		r, err := tx.Decide(ctx, r)
		if err != nil {
			return Request{}, err
		}
		return r, tx.Audit(ctx, requestEntry(r, actor, action, r.DecisionReason, &before, now))
	})
}

// decide locks request id and runs fn on it while it is pending; the issue log's rules (an approved
// request is returned unchanged when retryApproved; a pending one past RequestTTL is stored as
// expired and refused).
func (s *Service) decide(ctx context.Context, id string, now time.Time, retryApproved bool, fn func(Tx, Request) (Request, error)) (Request, error) {
	var out Request
	var expired bool
	err := s.repo.InTx(ctx, func(tx Tx) error {
		r, ok, err := tx.Lock(ctx, id)
		switch {
		case err != nil:
			return err
		case !ok:
			return errNotFound
		case r.Status == StatusApproved && retryApproved:
			out = r
			return nil
		case r.Status == StatusExpired:
			return errExpired
		case r.Status != StatusPending:
			return errDecided
		case !now.Before(r.ExpiresAt()):
			expired = true
			return expire(ctx, tx, r, now)
		}
		out, err = fn(tx, r)
		return err
	})
	if err == nil && expired {
		return Request{}, errExpired
	}
	return out, err
}

func expire(ctx context.Context, tx Tx, r Request, now time.Time) error {
	at := r.ExpiresAt()
	r.Status, r.DecidedBy, r.DecidedAt, r.DecisionReason = StatusExpired, SystemActor, &at, ExpiredReason
	r, err := tx.Decide(ctx, r)
	if err != nil {
		return err
	}
	return auditExpiry(ctx, tx, r, now)
}

func auditExpiry(ctx context.Context, tx Tx, r Request, now time.Time) error {
	before := r
	before.Status, before.DecidedBy, before.DecidedAt, before.DecisionReason = StatusPending, "", nil, ""
	return tx.Audit(ctx, requestEntry(r, SystemActor, "vendor_payment.expired", ExpiredReason, &before, now))
}

func (s *Service) expireStale(ctx context.Context) error {
	now := s.now().UTC()
	return s.repo.InTx(ctx, func(tx Tx) error {
		expired, err := tx.Expire(ctx, now, RequestTTL, ExpiredReason)
		if err != nil {
			return err
		}
		for _, r := range expired {
			if err := auditExpiry(ctx, tx, r, now); err != nil {
				return err
			}
		}
		return nil
	})
}

// Get and List first expire every stale pending request, so none is shown as still open.
func (s *Service) Get(ctx context.Context, id string) (Request, error) {
	if err := s.expireStale(ctx); err != nil {
		return Request{}, err
	}
	r, ok, err := s.repo.Get(ctx, id)
	if err == nil && !ok {
		err = errNotFound
	}
	return r, err
}

func (s *Service) List(ctx context.Context, f Filter) ([]Request, error) {
	f, err := cleanFilter(f, Statuses)
	if err != nil {
		return nil, err
	}
	if err := s.expireStale(ctx); err != nil {
		return nil, err
	}
	return s.repo.List(ctx, f)
}

// Vendors lists every vendor account with its totals; stale requests are expired first, so the
// pending counts are true.
func (s *Service) Vendors(ctx context.Context) ([]Vendor, error) {
	if err := s.expireStale(ctx); err != nil {
		return nil, err
	}
	return s.repo.Vendors(ctx)
}

func (s *Service) Disputes(ctx context.Context, f Filter) ([]Dispute, error) {
	f, err := cleanFilter(f, DisputeStatuses)
	if err != nil {
		return nil, err
	}
	return s.repo.Disputes(ctx, f)
}

func cleanFilter(f Filter, statuses []string) (Filter, error) {
	switch {
	case f.Limit <= 0:
		f.Limit = DefaultListLimit
	case f.Limit > MaxListLimit:
		f.Limit = MaxListLimit
	}
	if f.Status != "" && !contains(statuses, f.Status) {
		return Filter{}, apperr.Validation("status must be one of " + strings.Join(statuses, ", "))
	}
	if f.VendorID != "" {
		if err := validVendor(f.VendorID); err != nil {
			return Filter{}, err
		}
	}
	if f.Month != "" {
		if _, err := ParseMonth(f.Month); err != nil {
			return Filter{}, err
		}
	}
	return f, nil
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// OpenDispute records a vendor's reported mistake on a finished month's statement. Naming a voucher
// holds the part of its owed line still unpaid, from payment until the dispute is closed; the voucher
// must be a line of that vendor and month. Payments are not tied to lines: they settle the oldest
// months first, so the unpaid part is at most what may still be paid up to the line's month. A
// line paid before its dispute holds 0 and never blocks the vendor's other lines.
func (s *Service) OpenDispute(ctx context.Context, n NewDispute) (Dispute, error) {
	if err := audit.ValidReason(n.Reason); err != nil {
		return Dispute{}, err
	}
	if err := validVendor(n.VendorID); err != nil {
		return Dispute{}, err
	}
	month, err := ParseMonth(n.Month)
	if err != nil {
		return Dispute{}, err
	}
	if n.OpenedBy == "" {
		return Dispute{}, apperr.Validation("requester is required")
	}
	now := s.now().UTC()
	if !finished(month, now) {
		return Dispute{}, errMonthNotFinished
	}
	d := Dispute{VendorID: n.VendorID, Month: FormatMonth(month), VoucherID: n.VoucherID, Reason: strings.TrimSpace(n.Reason),
		OpenedBy: n.OpenedBy, OpenedAt: now, Status: DisputeOpen}
	var out Dispute
	err = s.repo.InTx(ctx, func(tx Tx) error {
		if _, err := tx.PostOwed(ctx, n.VendorID, now); err != nil {
			return err
		}
		ok, err := tx.LockVendor(ctx, n.VendorID)
		if err != nil {
			return err
		}
		if !ok {
			return errVendorNotFound
		}
		if d.VoucherID != nil {
			line, ok, err := tx.OwedLine(ctx, *d.VoucherID)
			if err != nil {
				return err
			}
			if !ok || line.VendorID != n.VendorID || !line.LaoMonth.Equal(month) {
				return errNotALine
			}
			// What may still be paid up to the line's month, other open holds excluded: the part of
			// that month's lines payments have not settled yet.
			p, err := tx.Payable(ctx, n.VendorID, month)
			if err != nil {
				return err
			}
			d.HeldLAK = min(line.AmountLAK, max(0, p.Available()))
		}
		if out, err = tx.InsertDispute(ctx, d); err != nil {
			return err
		}
		return tx.Audit(ctx, disputeEntry(out, out.OpenedBy, "vendor_dispute.opened", out.Reason, nil, now))
	})
	return out, err
}

// CloseDispute closes an open dispute with its resolution; its held line may be paid again. No
// money moves, so one person may close it (a correction of what is owed is not built: intent 0026
// spec, areas of concern).
func (s *Service) CloseDispute(ctx context.Context, id, actor, resolution string) (Dispute, error) {
	if err := audit.ValidReason(resolution); err != nil {
		return Dispute{}, err
	}
	if actor == "" {
		return Dispute{}, errApproverRequired
	}
	now := s.now().UTC()
	var out Dispute
	err := s.repo.InTx(ctx, func(tx Tx) error {
		d, ok, err := tx.LockDispute(ctx, id)
		switch {
		case err != nil:
			return err
		case !ok:
			return errDisputeNotFound
		case d.Status != DisputeOpen:
			return errDisputeClosed
		}
		before := d
		d.Status, d.ClosedBy, d.ClosedAt, d.Resolution = DisputeClosed, actor, &now, strings.TrimSpace(resolution)
		if out, err = tx.CloseDispute(ctx, d); err != nil {
			return err
		}
		return tx.Audit(ctx, disputeEntry(out, actor, "vendor_dispute.closed", out.Resolution, &before, now))
	})
	return out, err
}

// PostOwed posts every redeemed voucher's owed line not yet posted, batch by batch (cmd/payables).
// Safe to run any time and concurrently: a line is keyed by its voucher.
func (s *Service) PostOwed(ctx context.Context, batch int) (int, error) {
	if batch <= 0 {
		return 0, fmt.Errorf("payable: batch must be > 0, got %d", batch)
	}
	total := 0
	for {
		n, err := s.repo.PostOwed(ctx, s.now().UTC(), batch)
		total += n
		if err != nil || n < batch {
			return total, err
		}
		if err := ctx.Err(); err != nil {
			return total, err
		}
	}
}

func requestEntry(r Request, actor, action, reason string, before *Request, at time.Time) audit.Entry {
	e := audit.Entry{Actor: actor, Action: action, SubjectType: "vendor_payment", SubjectID: r.ID, Reason: reason, After: r, At: at}
	if before != nil {
		e.Before = *before
	}
	return e
}

func disputeEntry(d Dispute, actor, action, reason string, before *Dispute, at time.Time) audit.Entry {
	e := audit.Entry{Actor: actor, Action: action, SubjectType: "vendor_dispute", SubjectID: d.ID, Reason: reason, After: d, At: at}
	if before != nil {
		e.Before = *before
	}
	return e
}

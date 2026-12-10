package adjust

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/paperplanehq/tripbuddy-points-service/internal/audit"
	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// Dispute states (intent 0045 req. 1): only open changes; no_change and corrected are final.
const (
	DisputeOpen      = "open"
	DisputeNoChange  = "no_change"
	DisputeCorrected = "corrected"

	disputeSubject = "creator_dispute"
)

// DisputeStatuses and Channels are the vocabularies the migration CHECKs and the contract repeat.
var (
	DisputeStatuses = []string{DisputeOpen, DisputeNoChange, DisputeCorrected}
	Channels        = []string{"whatsapp", "messenger", "in_app", "email", "other"}
)

// Summary bounds in characters after trimming (req. 2).
const (
	MinSummary = 5
	MaxSummary = 1000
)

// Dispute is a creator_disputes row plus what is computed at read time (req. 3). Month is the
// disputed month's first day; RequestStatus is the linked request's status (read only).
type Dispute struct {
	ID             string     `json:"id"`
	UserID         string     `json:"user_id"`
	Month          time.Time  `json:"-"`
	PeriodMonth    string     `json:"period_month"`
	Channel        string     `json:"channel"`
	ReceivedAt     time.Time  `json:"received_at"`
	Summary        string     `json:"summary"`
	ClaimedLAK     *int64     `json:"claimed_lak,omitempty"`
	OpenedBy       string     `json:"opened_by"`
	OpenedAt       time.Time  `json:"opened_at"`
	AnsweredBy     string     `json:"answered_by,omitempty"`
	AnsweredAt     *time.Time `json:"answered_at,omitempty"`
	Status         string     `json:"status"`
	RequestID      string     `json:"adjustment_request_id,omitempty"`
	RequestStatus  string     `json:"request_status,omitempty"`
	ResolvedBy     string     `json:"resolved_by,omitempty"`
	ResolvedAt     *time.Time `json:"resolved_at,omitempty"`
	DecisionReason string     `json:"decision_reason,omitempty"`
	PayBy          *time.Time `json:"pay_by,omitempty"`

	Late           bool       `json:"late"`
	FirstAnswerDue time.Time  `json:"first_answer_due"`
	ResolveDue     time.Time  `json:"resolve_due"`
	FirstAnswerAt  *time.Time `json:"first_answer_at,omitempty"`
	Overdue        bool       `json:"overdue"`
}

// NewDispute is what staff record (req. 2). PeriodMonth is YYYY-MM, ReceivedAt RFC 3339 with an offset.
type NewDispute struct {
	UserID      string
	PeriodMonth string
	Channel     string
	ReceivedAt  string
	Summary     string
	ClaimedLAK  *int64
	OpenedBy    string
}

type DisputeFilter struct {
	Status      string
	PeriodMonth string
	UserID      string
	Overdue     bool
	Limit       int
}

// Statement is the creator's statement for the disputed month (req. 15), in LAK. MonthCloseLAK and
// FinalLAK are nil before the month closed.
type Statement struct {
	EstimateLAK       int64  `json:"estimate_lak"`
	MonthCloseLAK     *int64 `json:"month_close_lak"`
	FinalLAK          *int64 `json:"final_lak"`
	GuaranteeTopupLAK int64  `json:"guarantee_topup_lak"`
	CorrectionsLAK    int64  `json:"corrections_lak"`
	OwedLAK           int64  `json:"owed_lak"`
}

// AuditLine is one audit_log row of a dispute's trail.
type AuditLine struct {
	Actor  string    `json:"actor"`
	Action string    `json:"action"`
	Reason string    `json:"reason"`
	At     time.Time `json:"at"`
}

// DisputeDetail is GET /creator-disputes/{id}.
type DisputeDetail struct {
	Dispute
	Statement Statement   `json:"statement"`
	Request   *Request    `json:"request,omitempty"`
	Audit     []AuditLine `json:"audit"`
}

// DisputeTx is the dispute side of the request transaction.
type DisputeTx interface {
	// InsertDispute stores d; errDisputeOpen when the creator already has an open one for the month.
	InsertDispute(ctx context.Context, d Dispute) (Dispute, error)
	LockDispute(ctx context.Context, id string) (Dispute, bool, error)
	// LockDisputeByRequest locks the dispute whose current request is requestID.
	LockDisputeByRequest(ctx context.Context, requestID string) (Dispute, bool, error)
	AnswerDispute(ctx context.Context, d Dispute) (Dispute, error)
	LinkDispute(ctx context.Context, disputeID, requestID string) error
	// CloseDispute stores d's status, resolution and pay_by while it is open.
	CloseDispute(ctx context.Context, d Dispute) (Dispute, error)
}

// DisputeReader is the dispute read side of Repo.
type DisputeReader interface {
	GetDispute(ctx context.Context, id string) (Dispute, bool, error)
	ListDisputes(ctx context.Context, f DisputeFilter, month *time.Time) ([]Dispute, error)
	Statement(ctx context.Context, userID string, month time.Time) (Statement, error)
	Trail(ctx context.Context, subjectType, subjectID string) ([]AuditLine, error)
}

var (
	errDisputeNotFound = apperr.New(apperr.NotFound, "NOT_FOUND", "dispute not found")
	// ErrDisputeOpen: one open dispute per creator per month (pgrepo returns it on the unique index).
	ErrDisputeOpen   = apperr.New(apperr.Conflict, "DISPUTE_OPEN", "this creator already has an open dispute for this month")
	errDisputeClosed = apperr.New(apperr.Conflict, "DISPUTE_CLOSED", "this dispute is closed")
)

// OpenDispute records a dispute (req. 2).
func (s *Service) OpenDispute(ctx context.Context, n NewDispute) (Dispute, error) {
	now := s.now().UTC()
	d, err := checkDispute(n, now)
	if err != nil {
		return Dispute{}, err
	}
	err = s.repo.InTx(ctx, func(tx Tx) error {
		if d, err = tx.InsertDispute(ctx, d); err != nil {
			return err
		}
		return tx.Audit(ctx, disputeEntry(d, n.OpenedBy, "creator_dispute.opened", d.Summary, nil, now))
	})
	return withClock(d, now), err
}

func checkDispute(n NewDispute, now time.Time) (Dispute, error) {
	if err := validUserID(n.UserID); err != nil {
		return Dispute{}, err
	}
	if n.OpenedBy == "" {
		return Dispute{}, apperr.Validation("opened_by is required")
	}
	month, err := parseMonth(n.PeriodMonth)
	if err != nil {
		return Dispute{}, err
	}
	if !month.Before(laoMonth(now)) {
		return Dispute{}, apperr.Validation("period_month must be a month that has ended")
	}
	if !contains(Channels, n.Channel) {
		return Dispute{}, apperr.Validation("channel must be whatsapp, messenger, in_app, email or other")
	}
	received, err := time.Parse(time.RFC3339, n.ReceivedAt)
	switch {
	case err != nil:
		return Dispute{}, apperr.Validation("received_at must be an ISO-8601 time with an offset")
	case received.After(now):
		return Dispute{}, apperr.Validation("received_at must not be in the future")
	case received.Before(laoAt(month.AddDate(0, 1, 0), 0)):
		return Dispute{}, apperr.Validation("received_at must be after the disputed month ended")
	}
	summary := strings.TrimSpace(n.Summary)
	if c := utf8.RuneCountInString(summary); c < MinSummary || c > MaxSummary {
		return Dispute{}, apperr.Validation("summary must be 5 to 1,000 characters")
	}
	if n.ClaimedLAK != nil && *n.ClaimedLAK < 0 {
		return Dispute{}, apperr.Validation("claimed_lak must be 0 or more")
	}
	return Dispute{UserID: n.UserID, Month: month, Channel: n.Channel, ReceivedAt: received.UTC().Truncate(time.Microsecond), Summary: summary,
		ClaimedLAK: n.ClaimedLAK, OpenedBy: n.OpenedBy, OpenedAt: now, Status: DisputeOpen}, nil
}

// AnswerDispute records the first answer (req. 4); a second call returns the dispute unchanged.
func (s *Service) AnswerDispute(ctx context.Context, id, actor string) (Dispute, error) {
	if err := s.expireStale(ctx); err != nil {
		return Dispute{}, err
	}
	now := s.now().UTC()
	var out Dispute
	err := s.repo.InTx(ctx, func(tx Tx) error {
		d, err := lockOpenDispute(ctx, tx, id)
		if err != nil || d.AnsweredAt != nil {
			out = d
			return err
		}
		before := d
		d.AnsweredBy, d.AnsweredAt = actor, &now
		if out, err = tx.AnswerDispute(ctx, d); err != nil {
			return err
		}
		return tx.Audit(ctx, disputeEntry(out, actor, "creator_dispute.answered", "first answer sent to the creator", &before, now))
	})
	if err != nil {
		return Dispute{}, err
	}
	return s.readDispute(ctx, out.ID)
}

// NoChange closes an open dispute with no correction (req. 5); refused while its request is pending.
func (s *Service) NoChange(ctx context.Context, id, actor, reason string) (Dispute, error) {
	if err := audit.ValidReason(reason); err != nil {
		return Dispute{}, err
	}
	if err := s.expireStale(ctx); err != nil {
		return Dispute{}, err
	}
	now := s.now().UTC()
	err := s.repo.InTx(ctx, func(tx Tx) error {
		d, err := lockOpenDispute(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := noPendingCorrection(ctx, tx, d); err != nil {
			return err
		}
		before := d
		d.Status, d.ResolvedBy, d.ResolvedAt, d.DecisionReason = DisputeNoChange, actor, &now, strings.TrimSpace(reason)
		if d, err = tx.CloseDispute(ctx, d); err != nil {
			return err
		}
		return tx.Audit(ctx, disputeEntry(d, actor, "creator_dispute.no_change", d.DecisionReason, &before, now))
	})
	if err != nil {
		return Dispute{}, err
	}
	return s.readDispute(ctx, id)
}

// Disputes lists disputes, newest received_at first (req. 6). Stale requests expire first, so the
// linked request status is current.
func (s *Service) Disputes(ctx context.Context, f DisputeFilter) ([]Dispute, error) {
	if f.Status != "" && !contains(DisputeStatuses, f.Status) {
		return nil, apperr.Validation("status must be open, no_change or corrected")
	}
	var month *time.Time
	if f.PeriodMonth != "" {
		m, err := parseMonth(f.PeriodMonth)
		if err != nil {
			return nil, err
		}
		month = &m
	}
	switch {
	case f.Limit <= 0:
		f.Limit = DefaultListLimit
	case f.Limit > MaxListLimit:
		f.Limit = MaxListLimit
	}
	if err := s.expireStale(ctx); err != nil {
		return nil, err
	}
	limit := f.Limit
	if f.Overdue {
		// Only an open dispute can be overdue; open ones are few, so filter them all here.
		if f.Status != "" && f.Status != DisputeOpen {
			return []Dispute{}, nil
		}
		f.Status, f.Limit = DisputeOpen, maxOverdueScan
	}
	rows, err := s.repo.ListDisputes(ctx, f, month)
	if err != nil {
		return nil, err
	}
	now := s.now().UTC()
	out := make([]Dispute, 0, len(rows))
	for _, d := range rows {
		if d = withClock(d, now); (!f.Overdue || d.Overdue) && len(out) < limit {
			out = append(out, d)
		}
	}
	return out, nil
}

// maxOverdueScan bounds the open disputes read for overdue=true.
const maxOverdueScan = 10_000

// DisputeDetail is one dispute with the creator's statement for the month, the linked request and
// the audit trail (req. 6, 15).
func (s *Service) DisputeDetail(ctx context.Context, id string) (DisputeDetail, error) {
	if err := s.expireStale(ctx); err != nil {
		return DisputeDetail{}, err
	}
	d, err := s.readDispute(ctx, id)
	if err != nil {
		return DisputeDetail{}, err
	}
	out := DisputeDetail{Dispute: d}
	if out.Statement, err = s.repo.Statement(ctx, d.UserID, d.Month); err != nil {
		return DisputeDetail{}, err
	}
	if d.RequestID != "" {
		r, ok, err := s.repo.Get(ctx, d.RequestID)
		if err != nil {
			return DisputeDetail{}, err
		}
		if ok {
			out.Request = &r
		}
	}
	if out.Audit, err = s.repo.Trail(ctx, disputeSubject, d.ID); err != nil {
		return DisputeDetail{}, err
	}
	return out, nil
}

func (s *Service) readDispute(ctx context.Context, id string) (Dispute, error) {
	d, ok, err := s.repo.GetDispute(ctx, id)
	switch {
	case err != nil:
		return Dispute{}, err
	case !ok:
		return Dispute{}, errDisputeNotFound
	}
	return withClock(d, s.now().UTC()), nil
}

func lockOpenDispute(ctx context.Context, tx Tx, id string) (Dispute, error) {
	d, ok, err := tx.LockDispute(ctx, id)
	switch {
	case err != nil:
		return Dispute{}, err
	case !ok:
		return Dispute{}, errDisputeNotFound
	case d.Status != DisputeOpen:
		return Dispute{}, errDisputeClosed
	}
	return d, nil
}

func disputeEntry(d Dispute, actor, action, reason string, before *Dispute, at time.Time) audit.Entry {
	d.PeriodMonth = d.Month.Format("2006-01")
	e := audit.Entry{Actor: actor, Action: action, SubjectType: disputeSubject, SubjectID: d.ID, Reason: reason, After: d, At: at}
	if before != nil {
		b := *before
		b.PeriodMonth = b.Month.Format("2006-01")
		e.Before = b
	}
	return e
}

// withClock fills the values computed at read time (req. 3).
func withClock(d Dispute, now time.Time) Dispute {
	d.PeriodMonth = d.Month.Format("2006-01")
	d.Late = Late(d.Month, d.ReceivedAt)
	d.FirstAnswerDue = FirstAnswerDue(d.ReceivedAt)
	d.ResolveDue = ResolveDue(d.Month, d.ReceivedAt)
	d.FirstAnswerAt = d.AnsweredAt
	if d.FirstAnswerAt == nil {
		d.FirstAnswerAt = d.ResolvedAt
	}
	d.Overdue = (d.FirstAnswerAt == nil && now.After(d.FirstAnswerDue)) || (d.Status == DisputeOpen && now.After(d.ResolveDue))
	return d
}

func parseMonth(raw string) (time.Time, error) {
	m, err := time.Parse("2006-01", raw)
	if err != nil {
		return time.Time{}, apperr.Validation("period_month must be YYYY-MM")
	}
	return m, nil
}

func contains(set []string, v string) bool {
	for _, s := range set {
		if s == v {
			return true
		}
	}
	return false
}

// The clock (req. 3). Dates are Lao dates held as midnight UTC (earn.LaoDay); instants are UTC.

// DisputeDay is the last Lao day of M+1 on which a dispute of M is on time (Spec :246).
const DisputeDay = 20

// PayDay is the Lao day of M+1 by which M is paid (Spec :247).
const PayDay = 25

// laoMonth is the first day of now's Lao month.
func laoMonth(now time.Time) time.Time {
	d := earn.LaoDay(now)
	return time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// laoAt is hour:00 Lao time on Lao date day, in UTC.
func laoAt(day time.Time, hour int) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), hour, 0, 0, 0, earn.Lao).UTC()
}

// workingDayAfter is the n-th working day (Monday to Friday, no holidays) after Lao date day.
func workingDayAfter(day time.Time, n int) time.Time {
	for n > 0 {
		day = day.AddDate(0, 0, 1)
		if wd := day.Weekday(); wd != time.Saturday && wd != time.Sunday {
			n--
		}
	}
	return day
}

// Late: the dispute arrived after the 20th of M+1 (Lao date).
func Late(month, receivedAt time.Time) bool {
	return earn.LaoDay(receivedAt).After(month.AddDate(0, 1, DisputeDay-1))
}

// FirstAnswerDue is 18:00 Lao on the first working day after the Lao date of receivedAt.
func FirstAnswerDue(receivedAt time.Time) time.Time {
	return laoAt(workingDayAfter(earn.LaoDay(receivedAt), 1), 18)
}

// ResolveDue is 00:00 Lao on the 25th of M+1; for a late dispute the 25th of the month after the Lao
// month of receivedAt (the next payment it can still reach).
func ResolveDue(month, receivedAt time.Time) time.Time {
	base := month
	if Late(month, receivedAt) {
		base = laoMonth(receivedAt)
	}
	return laoAt(base.AddDate(0, 1, PayDay-1), 0)
}

// PayBy is the payment target of a correction of month approved at approvedAt (req. 3): the later of
// the end of the 25th of K+1 and 18:00 Lao on the second working day after approvedAt's Lao date.
// No payout batch exists before intent 0043, so K is the disputed month itself (req. 3 case 2).
func PayBy(month, approvedAt time.Time) time.Time {
	endOfPayDay := laoAt(month.AddDate(0, 1, PayDay), 0)
	twoDays := laoAt(workingDayAfter(earn.LaoDay(approvedAt), 2), 18)
	if twoDays.After(endOfPayDay) {
		return twoDays
	}
	return endOfPayDay
}

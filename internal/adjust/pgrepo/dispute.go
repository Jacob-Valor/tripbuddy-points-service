package pgrepo

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/paperplanehq/tripbuddy-points-service/internal/adjust"
	"github.com/paperplanehq/tripbuddy-points-service/internal/adjust/pgrepo/adjustdb"
	"github.com/paperplanehq/tripbuddy-points-service/internal/creatorcash"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
)

// Creator cash side of the transaction (intent 0045).

func (t tx) LockKey(ctx context.Context, key string) error { return t.q.LockAdjustKey(ctx, key) }

func (t tx) Hold(ctx context.Context, id int64) (adjust.Hold, bool, error) {
	h, err := t.q.GetHold(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return adjust.Hold{}, false, nil
	}
	if err != nil {
		return adjust.Hold{}, false, err
	}
	return adjust.Hold{ID: h.ID, Month: h.PeriodMonth.Time, UserID: h.UserID, AmountLAK: h.AmountLak}, true, nil
}

func (t tx) HoldRequest(ctx context.Context, holdID int64) (string, error) {
	s, err := t.q.HoldRequestStatus(ctx, pgtype.Int8{Int64: holdID, Valid: true})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return s, err
}

func (t tx) Status(ctx context.Context, id string) (string, error) {
	var uid pgtype.UUID
	if err := uid.Scan(id); err != nil {
		return "", nil
	}
	row, err := t.q.GetAdjustment(ctx, uid)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return row.AdjustmentRequest.Status, err
}

// LockCreator is 0041's lock through creator/pgrepo: ensure the creators row, then FOR UPDATE.
func (t tx) LockCreator(ctx context.Context, userID string, now time.Time) error {
	if err := t.creator.EnsureCreator(ctx, userID, now); err != nil {
		return err
	}
	_, _, err := t.creator.LockCreator(ctx, userID)
	return err
}

// WriteCash runs the creatorcash service in this transaction (creatorcash/pgrepo.WithTx).
func (t tx) WriteCash(ctx context.Context, c creatorcash.Correction) (*int64, error) {
	return creatorcash.ApplyCorrection(ctx, t.cash, c)
}

func (t tx) NeedsCorrection(ctx context.Context, entryID int64, userID string) (bool, error) {
	return t.q.NeedsCorrection(ctx, adjustdb.NeedsCorrectionParams{EntryID: entryID, UserID: userID})
}

// Disputes.

func (t tx) InsertDispute(ctx context.Context, d adjust.Dispute) (adjust.Dispute, error) {
	var claimed pgtype.Int8
	if d.ClaimedLAK != nil {
		claimed = pgtype.Int8{Int64: *d.ClaimedLAK, Valid: true}
	}
	row, err := t.q.InsertDispute(ctx, adjustdb.InsertDisputeParams{UserID: d.UserID, PeriodMonth: date(d.Month), Channel: d.Channel,
		ReceivedAt: ts(d.ReceivedAt), Summary: d.Summary, ClaimedLak: claimed, OpenedBy: d.OpenedBy, OpenedAt: ts(d.OpenedAt)})
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" && pe.ConstraintName == "creator_disputes_one_open_idx" {
		return adjust.Dispute{}, adjust.ErrDisputeOpen
	}
	return toDispute(row, pgtype.Text{}), err
}

func (t tx) LockDispute(ctx context.Context, id string) (adjust.Dispute, bool, error) {
	var uid pgtype.UUID
	if err := uid.Scan(id); err != nil {
		return adjust.Dispute{}, false, nil
	}
	return oneDispute(t.q.LockDispute(ctx, uid))
}

func (t tx) LockDisputeByRequest(ctx context.Context, requestID string) (adjust.Dispute, bool, error) {
	var uid pgtype.UUID
	if err := uid.Scan(requestID); err != nil {
		return adjust.Dispute{}, false, err
	}
	return oneDispute(t.q.LockDisputeByRequest(ctx, uid))
}

func (t tx) AnswerDispute(ctx context.Context, d adjust.Dispute) (adjust.Dispute, error) {
	id, err := uuid(d.ID)
	if err != nil {
		return adjust.Dispute{}, err
	}
	row, err := t.q.AnswerDispute(ctx, adjustdb.AnswerDisputeParams{AnsweredBy: text(d.AnsweredBy), AnsweredAt: optTS(d.AnsweredAt), ID: id})
	return toDispute(row, pgtype.Text{}), err
}

func (t tx) LinkDispute(ctx context.Context, disputeID, requestID string) error {
	id, err := uuid(disputeID)
	if err != nil {
		return err
	}
	req, err := uuid(requestID)
	if err != nil {
		return err
	}
	return t.q.LinkDispute(ctx, adjustdb.LinkDisputeParams{AdjustmentRequestID: req, ID: id})
}

func (t tx) CloseDispute(ctx context.Context, d adjust.Dispute) (adjust.Dispute, error) {
	id, err := uuid(d.ID)
	if err != nil {
		return adjust.Dispute{}, err
	}
	row, err := t.q.CloseDispute(ctx, adjustdb.CloseDisputeParams{Status: d.Status, ResolvedBy: text(d.ResolvedBy), ResolvedAt: optTS(d.ResolvedAt),
		DecisionReason: text(d.DecisionReason), PayBy: optTS(d.PayBy), ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return adjust.Dispute{}, errors.New("dispute was not open")
	}
	return toDispute(row, pgtype.Text{}), err
}

// Reads.

func (r *Repo) GetDispute(ctx context.Context, id string) (adjust.Dispute, bool, error) {
	var uid pgtype.UUID
	if err := uid.Scan(id); err != nil {
		return adjust.Dispute{}, false, nil
	}
	row, err := r.q.GetDispute(ctx, uid)
	if errors.Is(err, pgx.ErrNoRows) {
		return adjust.Dispute{}, false, nil
	}
	if err != nil {
		return adjust.Dispute{}, false, pgutil.Busy(ctx, err)
	}
	return toDispute(row.CreatorDispute, row.RequestStatus), true, nil
}

func (r *Repo) ListDisputes(ctx context.Context, f adjust.DisputeFilter, month *time.Time) ([]adjust.Dispute, error) {
	p := adjustdb.ListDisputesParams{Status: text(f.Status), UserID: text(f.UserID), RowLimit: int32(f.Limit)} //nolint:gosec // adjust.Service bounds it
	if month != nil {
		p.PeriodMonth = date(*month)
	}
	rows, err := r.q.ListDisputes(ctx, p)
	if err != nil {
		return nil, pgutil.Busy(ctx, err)
	}
	out := make([]adjust.Dispute, 0, len(rows))
	for _, row := range rows {
		out = append(out, toDispute(row.CreatorDispute, row.RequestStatus))
	}
	return out, nil
}

func (r *Repo) Statement(ctx context.Context, userID string, month time.Time) (adjust.Statement, error) {
	row, err := r.q.CreatorStatement(ctx, adjustdb.CreatorStatementParams{UserID: userID, FirstDay: date(month), NextFirstDay: date(month.AddDate(0, 1, 0))})
	if err != nil {
		return adjust.Statement{}, pgutil.Busy(ctx, err)
	}
	s := adjust.Statement{EstimateLAK: row.EstimateLak, GuaranteeTopupLAK: row.GuaranteeTopupLak, CorrectionsLAK: row.CorrectionsLak, OwedLAK: row.OwedLak}
	if row.Closed {
		closeLAK, final := row.MonthCloseLak, row.EstimateLak+row.MonthCloseLak
		s.MonthCloseLAK, s.FinalLAK = &closeLAK, &final
	}
	return s, nil
}

func (r *Repo) Trail(ctx context.Context, subjectType, subjectID string) ([]adjust.AuditLine, error) {
	rows, err := r.q.SubjectAudit(ctx, adjustdb.SubjectAuditParams{SubjectType: subjectType, SubjectID: subjectID})
	if err != nil {
		return nil, pgutil.Busy(ctx, err)
	}
	out := make([]adjust.AuditLine, 0, len(rows))
	for _, a := range rows {
		out = append(out, adjust.AuditLine{Actor: a.Actor, Action: a.Action, Reason: a.Reason, At: a.CreatedAt.Time.UTC()})
	}
	return out, nil
}

func oneDispute(row adjustdb.CreatorDispute, err error) (adjust.Dispute, bool, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return adjust.Dispute{}, false, nil
	}
	if err != nil {
		return adjust.Dispute{}, false, err
	}
	return toDispute(row, pgtype.Text{}), true, nil
}

func toDispute(d adjustdb.CreatorDispute, requestStatus pgtype.Text) adjust.Dispute {
	out := adjust.Dispute{ID: d.ID.String(), UserID: d.UserID, Month: d.PeriodMonth.Time, Channel: d.Channel, ReceivedAt: d.ReceivedAt.Time.UTC(),
		Summary: d.Summary, OpenedBy: d.OpenedBy, OpenedAt: d.OpenedAt.Time.UTC(), AnsweredBy: d.AnsweredBy.String, AnsweredAt: optTime(d.AnsweredAt),
		Status: d.Status, RequestStatus: requestStatus.String, ResolvedBy: d.ResolvedBy.String, ResolvedAt: optTime(d.ResolvedAt),
		DecisionReason: d.DecisionReason.String, PayBy: optTime(d.PayBy)}
	if d.ClaimedLak.Valid {
		v := d.ClaimedLak.Int64
		out.ClaimedLAK = &v
	}
	if d.AdjustmentRequestID.Valid {
		out.RequestID = d.AdjustmentRequestID.String()
	}
	return out
}

func uuid(id string) (pgtype.UUID, error) {
	var u pgtype.UUID
	return u, u.Scan(id)
}

func optTime(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	v := t.Time.UTC()
	return &v
}

func optTS(t *time.Time) pgtype.Timestamptz {
	if t == nil {
		return pgtype.Timestamptz{}
	}
	return ts(*t)
}

func date(t time.Time) pgtype.Date { return pgtype.Date{Time: t, Valid: true} }

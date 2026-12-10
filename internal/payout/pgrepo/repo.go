// Package pgrepo implements payout.Repo with pgx and sqlc (payoutdb, from db/queries/payout.sql). It
// locks creators rows through internal/creator/pgrepo and writes audit rows in the same transaction.
package pgrepo

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	auditpg "github.com/paperplanehq/tripbuddy-points-service/internal/audit/pgrepo"
	creatorpg "github.com/paperplanehq/tripbuddy-points-service/internal/creator/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/payout"
	"github.com/paperplanehq/tripbuddy-points-service/internal/payout/pgrepo/payoutdb"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
)

type Repo struct {
	pool *pgxpool.Pool
	q    *payoutdb.Queries
}

var _ payout.Repo = (*Repo)(nil)

func New(pool *pgxpool.Pool) *Repo { return &Repo{pool: pool, q: payoutdb.New(pool)} }

func (r *Repo) InTx(ctx context.Context, fn func(payout.Tx) error) error {
	err := pgx.BeginFunc(ctx, r.pool, func(t pgx.Tx) error {
		return fn(tx{q: payoutdb.New(t), creators: creatorpg.WithTx(t), Writer: auditpg.NewWriter(t)})
	})
	return pgutil.Busy(ctx, err)
}

func (r *Repo) Get(ctx context.Context, id string) (payout.Batch, bool, error) {
	uid, ok := parseID(id)
	if !ok {
		return payout.Batch{}, false, nil
	}
	var out payout.Batch
	found := false
	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(t pgx.Tx) error {
		q := r.q.WithTx(t)
		b, err := q.GetBatch(ctx, uid)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		lines, err := q.BatchLines(ctx, uid)
		if err != nil {
			return err
		}
		exports, err := q.BatchExports(ctx, uid)
		if err != nil {
			return err
		}
		out, found = toBatch(b), true
		out.Lines = toLines(lines)
		for _, e := range exports {
			out.Exports = append(out.Exports, toExport(e))
		}
		return nil
	})
	return out, found, pgutil.Busy(ctx, err)
}

func (r *Repo) List(ctx context.Context, f payout.Filter) ([]payout.Batch, error) {
	p := payoutdb.ListBatchesParams{RowLimit: int32(f.Limit)} //nolint:gosec // capped at payout.MaxListLimit
	if f.Status != "" {
		p.Status = pgtype.Text{String: f.Status, Valid: true}
	}
	if f.Month != "" {
		m, err := payout.ParseMonth(f.Month)
		if err != nil {
			return nil, err
		}
		p.Month = date(m)
	}
	rows, err := r.q.ListBatches(ctx, p)
	if err != nil {
		return nil, pgutil.Busy(ctx, err)
	}
	out := make([]payout.Batch, 0, len(rows))
	for _, b := range rows {
		out = append(out, toBatch(b))
	}
	return out, nil
}

type tx struct {
	q        *payoutdb.Queries
	creators creatorpg.Tx
	auditpg.Writer
}

func (t tx) LockCreators(ctx context.Context, ids []string) error {
	for _, id := range ids {
		if _, _, err := t.creators.LockCreator(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

func (t tx) Candidates(ctx context.Context, kind string, month time.Time) ([]string, error) {
	if kind == payout.KindExtra {
		return t.q.ExtraCandidates(ctx, date(month))
	}
	return t.q.MonthlyCandidates(ctx)
}

func (t tx) Facts(ctx context.Context, ids []string, month, now time.Time, grace time.Duration) ([]payout.Facts, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := t.q.PayoutFacts(ctx, payoutdb.PayoutFactsParams{
		UserIds: ids, Month: date(month), NextMonth: date(month.AddDate(0, 1, 0)), Now: ts(now),
		DeletionGraceSeconds: int64(grace / time.Second),
	})
	if err != nil {
		return nil, err
	}
	out := make([]payout.Facts, 0, len(rows))
	for _, r := range rows {
		f := payout.Facts{UserID: r.UserID, Creator: r.Creator, PayoutReady: r.PayoutReady, PayoutReadyFirstAt: optTime(r.PayoutReadyFirstAt),
			Held: r.Held, OwedLAK: r.OwedLak, MigrationLAK: r.MigrationLak, ToPoints: r.ToPoints, DeletionFinal: r.DeletionFinal}
		if r.OpenLineBatch.Valid {
			f.OpenLineBatch = r.OpenLineBatch.String()
		}
		if r.ReleasedHoldID.Valid {
			f.ReleasedHoldID = r.ReleasedHoldID.String()
		}
		if r.OldestUnpaid.Valid {
			f.OldestUnpaid = new(r.OldestUnpaid.Time)
		}
		if r.OwedSince.Valid {
			f.OwedSince = new(r.OwedSince.Time)
		}
		out = append(out, f)
	}
	return out, nil
}

func (t tx) MonthClosed(ctx context.Context, month time.Time) (bool, error) {
	return t.q.MonthClosed(ctx, date(month))
}

func (t tx) LiveMonthly(ctx context.Context, month time.Time) (bool, error) {
	return t.q.LiveMonthly(ctx, date(month))
}

func (t tx) OpenDisputes(ctx context.Context, month time.Time) (int, error) {
	n, err := t.q.OpenDisputes(ctx, date(month))
	return int(n), err
}

func (t tx) InsertBatch(ctx context.Context, b payout.Batch) (payout.Batch, error) {
	m, err := payout.ParseMonth(b.Month)
	if err != nil {
		return payout.Batch{}, err
	}
	row, err := t.q.InsertBatch(ctx, payoutdb.InsertBatchParams{Kind: b.Kind, PeriodMonth: date(m), LineCount: int32(b.LineCount), //nolint:gosec // one line per creator
		TotalLak: b.TotalLAK, RequestedBy: b.RequestedBy, RequestedAt: ts(b.RequestedAt)})
	if err != nil {
		return payout.Batch{}, err
	}
	out := toBatch(row)
	for _, l := range b.Lines {
		p := payoutdb.InsertLineParams{BatchID: row.ID, UserID: l.UserID, GrossLak: l.GrossLAK, WithholdingLak: l.WithholdingLAK,
			NetLak: l.NetLAK, Bank: l.Bank, AccountLast4: l.AccountLast4, PaidAnyway: l.PaidAnyway, Deletion: l.Deletion, Late: l.Late}
		if l.ReleasedHoldID != nil {
			p.ReleasedHoldID, _ = parseID(*l.ReleasedHoldID)
		}
		line, err := t.q.InsertLine(ctx, p)
		if err != nil {
			return payout.Batch{}, err
		}
		out.Lines = append(out.Lines, toLine(line))
	}
	return out, nil
}

func (t tx) LockBatch(ctx context.Context, id string) (payout.Batch, bool, error) {
	uid, ok := parseID(id)
	if !ok {
		return payout.Batch{}, false, nil
	}
	b, err := t.q.LockBatch(ctx, uid)
	if errors.Is(err, pgx.ErrNoRows) {
		return payout.Batch{}, false, nil
	}
	if err != nil {
		return payout.Batch{}, false, err
	}
	return toBatch(b), true, nil
}

func (t tx) LockBatches(ctx context.Context, ids []string) error {
	return t.q.LockBatches(ctx, uuids(ids))
}

func (t tx) Decide(ctx context.Context, b payout.Batch) (payout.Batch, error) {
	uid, _ := parseID(b.ID)
	p := payoutdb.DecideBatchParams{ID: uid, Status: b.Status, DecidedBy: text(b.DecidedBy), DecisionReason: text(b.DecisionReason)}
	if b.DecidedAt != nil {
		p.DecidedAt = ts(*b.DecidedAt)
	}
	if b.ApprovedTotalLAK != nil {
		p.ApprovedTotalLak = pgtype.Int8{Int64: *b.ApprovedTotalLAK, Valid: true}
	}
	row, err := t.q.DecideBatch(ctx, p)
	if err != nil {
		return payout.Batch{}, err
	}
	return toBatch(row), nil
}

func (t tx) Lines(ctx context.Context, batchID string) ([]payout.Line, error) {
	uid, _ := parseID(batchID)
	rows, err := t.q.BatchLines(ctx, uid)
	return toLines(rows), err
}

func (t tx) Held(ctx context.Context, users []string) ([]string, error) {
	if len(users) == 0 {
		return nil, nil
	}
	return t.q.HeldUsers(ctx, users)
}

func (t tx) CancelLines(ctx context.Context, batchID string, users []string, cause string) ([]payout.Line, error) {
	uid, _ := parseID(batchID)
	rows, err := t.q.CancelLines(ctx, payoutdb.CancelLinesParams{BatchID: uid, Cause: pgtype.Text{String: cause, Valid: true},
		AllLines: users == nil, Users: users})
	return toLines(rows), err
}

func (t tx) CloseDone(ctx context.Context, ids []string, now time.Time) error {
	return t.q.CloseDoneBatches(ctx, payoutdb.CloseDoneBatchesParams{Ids: uuids(ids), Now: ts(now)})
}

func (t tx) ExpireStale(ctx context.Context, cutoff time.Time, reason string) ([]payout.Batch, error) {
	rows, err := t.q.ExpireStaleBatches(ctx, payoutdb.ExpireStaleBatchesParams{Cutoff: ts(cutoff),
		TtlSeconds: int64(payout.BatchTTL / time.Second), Reason: pgtype.Text{String: reason, Valid: true}})
	if err != nil {
		return nil, err
	}
	out := make([]payout.Batch, 0, len(rows))
	for _, b := range rows {
		out = append(out, toBatch(b))
	}
	return out, nil
}

func (t tx) Line(ctx context.Context, batchID, userID string) (payout.Line, bool, error) {
	uid, ok := parseID(batchID)
	if !ok {
		return payout.Line{}, false, nil
	}
	return oneLine(t.q.GetLine(ctx, payoutdb.GetLineParams{BatchID: uid, UserID: userID}))
}

func (t tx) OpenLine(ctx context.Context, userID string) (payout.Line, bool, error) {
	return oneLine(t.q.OpenLine(ctx, userID))
}

func oneLine(l payoutdb.CreatorPayoutLine, err error) (payout.Line, bool, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return payout.Line{}, false, nil
	}
	if err != nil {
		return payout.Line{}, false, err
	}
	return toLine(l), true, nil
}

func (t tx) InsertExport(ctx context.Context, e payout.Export) (payout.Export, error) {
	uid, _ := parseID(e.BatchID)
	row, err := t.q.InsertExport(ctx, payoutdb.InsertExportParams{BatchID: uid, Format: e.Format, RowCount: int32(e.RowCount), //nolint:gosec // one row per creator
		FileGrossLak: e.FileGrossLAK, FileNetLak: e.FileNetLAK, FileSha256: e.FileSHA256, Matched: e.Matched, ExportedBy: e.ExportedBy,
		ExportedAt: ts(e.ExportedAt)})
	if err != nil {
		return payout.Export{}, err
	}
	return toExport(row), nil
}

func (t tx) SetExportID(ctx context.Context, batchID string, users []string, exportID string) error {
	bid, _ := parseID(batchID)
	eid, _ := parseID(exportID)
	return t.q.SetExportID(ctx, payoutdb.SetExportIDParams{BatchID: bid, ExportID: eid, Users: users})
}

func (t tx) InsertPayout(ctx context.Context, l payout.Line, bankReference, actor string, at time.Time) (int64, error) {
	return t.q.InsertPayout(ctx, payoutdb.InsertPayoutParams{UserID: l.UserID, AmountLak: -l.GrossLAK, BatchID: l.BatchID,
		BankReference: pgtype.Text{String: bankReference, Valid: true}, CreatedBy: actor, CreatedAt: ts(at)})
}

func (t tx) RecordLine(ctx context.Context, l payout.Line) (payout.Line, error) {
	bid, _ := parseID(l.BatchID)
	p := payoutdb.RecordLineParams{BatchID: bid, UserID: l.UserID, Status: l.Status, CancelCause: text(l.CancelCause),
		BankReference: text(l.BankReference), FailedReason: text(l.FailedReason), ConfirmReason: text(l.ConfirmReason),
		RecordedBy: text(l.RecordedBy)}
	if l.PayoutEntryID != nil {
		p.PayoutEntryID = pgtype.Int8{Int64: *l.PayoutEntryID, Valid: true}
	}
	if l.RecordedAt != nil {
		p.RecordedAt = ts(*l.RecordedAt)
	}
	row, err := t.q.RecordLine(ctx, p)
	if err != nil {
		return payout.Line{}, err
	}
	return toLine(row), nil
}

func (t tx) OpenHolds(ctx context.Context) ([]payout.Hold, error) {
	rows, err := t.q.OpenHolds(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]payout.Hold, 0, len(rows))
	for _, h := range rows {
		out = append(out, toHold(h))
	}
	return out, nil
}

func (t tx) Hold(ctx context.Context, id string) (payout.Hold, bool, error) {
	uid, ok := parseID(id)
	if !ok {
		return payout.Hold{}, false, nil
	}
	return oneHold(t.q.GetHold(ctx, uid))
}

func (t tx) LockHold(ctx context.Context, id string) (payout.Hold, bool, error) {
	uid, ok := parseID(id)
	if !ok {
		return payout.Hold{}, false, nil
	}
	return oneHold(t.q.LockHold(ctx, uid))
}

func oneHold(h payoutdb.CreatorPayoutHold, err error) (payout.Hold, bool, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return payout.Hold{}, false, nil
	}
	if err != nil {
		return payout.Hold{}, false, err
	}
	return toHold(h), true, nil
}

func (t tx) KnownCreator(ctx context.Context, userID string) (bool, error) {
	return t.q.KnownCreator(ctx, userID)
}

func (t tx) InsertHold(ctx context.Context, h payout.Hold) (payout.Hold, error) {
	row, err := t.q.InsertFraudHold(ctx, payoutdb.InsertFraudHoldParams{UserID: h.UserID, Reason: text(h.Reason), PlacedBy: h.PlacedBy,
		PlacedAt: ts(h.PlacedAt)})
	if err != nil {
		return payout.Hold{}, err
	}
	return toHold(row), nil
}

func (t tx) ReleaseHold(ctx context.Context, h payout.Hold) (payout.Hold, error) {
	uid, _ := parseID(h.ID)
	p := payoutdb.ReleaseHoldParams{ID: uid, Outcome: text(h.Outcome), ReleasedBy: text(h.ReleasedBy), ReleaseReason: text(h.ReleaseReason)}
	if h.ReleasedAt != nil {
		p.ReleasedAt = ts(*h.ReleasedAt)
	}
	if h.RequestID != nil {
		p.RequestID, _ = parseID(*h.RequestID)
	}
	row, err := t.q.ReleaseHold(ctx, p)
	if err != nil {
		return payout.Hold{}, err
	}
	return toHold(row), nil
}

func (t tx) ApprovedFraudDeduction(ctx context.Context, requestID, userID string) (bool, error) {
	uid, ok := parseID(requestID)
	if !ok {
		return false, nil
	}
	return t.q.ApprovedFraudDeduction(ctx, payoutdb.ApprovedFraudDeductionParams{ID: uid, UserID: userID})
}

func (t tx) LatestClosedMonth(ctx context.Context) (time.Time, bool, error) {
	m, err := t.q.LatestClosedMonth(ctx)
	return m.Time, m.Valid, err
}

// BanHolds is the ledger's ban port bound to one event transaction (spec req. 13): it writes only
// the hold row, never a line, a batch or an audit row; the hold row with its event_id is the record.
type BanHolds struct {
	q          *payoutdb.Queries
	creators   creatorpg.Tx
	reviewDays int
}

// BanHoldsIn binds the port to t; reviewDays is CREATOR_BAN_HOLD_DAYS.
func BanHoldsIn(t pgx.Tx, reviewDays int) BanHolds {
	return BanHolds{q: payoutdb.New(t), creators: creatorpg.WithTx(t), reviewDays: reviewDays}
}

// Banned opens the user's ban hold when the user has a creators row or creator cash, or moves the
// open one to this newer ban, under the creators lock when the row exists.
func (b BanHolds) Banned(ctx context.Context, userID, eventID, kind string, until *time.Time, bannedAt, receivedAt time.Time) error {
	h, err := payout.BanHold(kind, until, bannedAt, b.reviewDays)
	if err != nil {
		return err
	}
	if _, _, err := b.creators.LockCreator(ctx, userID); err != nil {
		return err
	}
	p := payoutdb.PutBanHoldParams{UserID: userID, Kind: h.Kind, EventID: eventID, PlacedAt: ts(receivedAt)}
	if h.EndsAt != nil {
		p.EndsAt = ts(*h.EndsAt)
	}
	if h.ReviewDueAt != nil {
		p.ReviewDueAt = ts(*h.ReviewDueAt)
	}
	_, err = b.q.PutBanHold(ctx, p)
	return err
}

// Unbanned releases the user's open ban hold (system, outcome released); the reason names the event.
func (b BanHolds) Unbanned(ctx context.Context, userID, eventID string, at time.Time) error {
	if _, _, err := b.creators.LockCreator(ctx, userID); err != nil {
		return err
	}
	_, err := b.q.ReleaseBanHold(ctx, payoutdb.ReleaseBanHoldParams{UserID: userID, ReleasedAt: ts(at),
		ReleaseReason: pgtype.Text{String: "user.unbanned " + eventID, Valid: true}})
	return err
}

func toHold(h payoutdb.CreatorPayoutHold) payout.Hold {
	return payout.Hold{ID: h.ID.String(), UserID: h.UserID, Kind: h.Kind, Reason: optText(h.Reason), EventID: optText(h.EventID),
		PlacedBy: h.PlacedBy, PlacedAt: h.PlacedAt.Time.UTC(), EndsAt: optTime(h.EndsAt), ReviewDueAt: optTime(h.ReviewDueAt),
		ReleasedBy: optText(h.ReleasedBy), ReleasedAt: optTime(h.ReleasedAt), ReleaseReason: optText(h.ReleaseReason),
		Outcome: optText(h.Outcome), RequestID: optUUID(h.RequestID)}
}

func toExport(e payoutdb.CreatorPayoutExport) payout.Export {
	return payout.Export{ID: e.ID.String(), BatchID: e.BatchID.String(), Format: e.Format, RowCount: int(e.RowCount),
		FileGrossLAK: e.FileGrossLak, FileNetLAK: e.FileNetLak, FileSHA256: e.FileSha256, Matched: e.Matched,
		ExportedBy: e.ExportedBy, ExportedAt: e.ExportedAt.Time.UTC()}
}

func toBatch(b payoutdb.CreatorPayoutBatch) payout.Batch {
	out := payout.Batch{ID: b.ID.String(), Kind: b.Kind, Month: payout.FormatMonth(b.PeriodMonth.Time), Status: b.Status,
		LineCount: int(b.LineCount), TotalLAK: b.TotalLak, RequestedBy: b.RequestedBy, RequestedAt: b.RequestedAt.Time.UTC(),
		DecidedBy: optText(b.DecidedBy), DecidedAt: optTime(b.DecidedAt), DecisionReason: optText(b.DecisionReason),
		ClosedAt: optTime(b.ClosedAt)}
	if b.ApprovedTotalLak.Valid {
		out.ApprovedTotalLAK = new(b.ApprovedTotalLak.Int64)
	}
	if b.Status == payout.StatusPending {
		out.ExpiresAt = new(out.RequestedAt.Add(payout.BatchTTL))
	}
	return out
}

func toLines(rows []payoutdb.CreatorPayoutLine) []payout.Line {
	out := make([]payout.Line, 0, len(rows))
	for _, l := range rows {
		out = append(out, toLine(l))
	}
	return out
}

func toLine(l payoutdb.CreatorPayoutLine) payout.Line {
	out := payout.Line{BatchID: l.BatchID.String(), UserID: l.UserID, GrossLAK: l.GrossLak, WithholdingLAK: l.WithholdingLak,
		NetLAK: l.NetLak, Bank: l.Bank, AccountLast4: l.AccountLast4, PaidAnyway: l.PaidAnyway, Deletion: l.Deletion, Late: l.Late,
		ReleasedHoldID: optUUID(l.ReleasedHoldID), Status: l.Status, CancelCause: optText(l.CancelCause), ExportID: optUUID(l.ExportID),
		BankReference: optText(l.BankReference), FailedReason: optText(l.FailedReason), ConfirmReason: optText(l.ConfirmReason),
		RecordedBy: optText(l.RecordedBy), RecordedAt: optTime(l.RecordedAt)}
	if l.PayoutEntryID.Valid {
		out.PayoutEntryID = new(l.PayoutEntryID.Int64)
	}
	return out
}

func parseID(id string) (pgtype.UUID, bool) {
	var u pgtype.UUID
	if err := u.Scan(id); err != nil {
		return pgtype.UUID{}, false
	}
	return u, u.Valid
}

func uuids(ids []string) []pgtype.UUID {
	out := make([]pgtype.UUID, 0, len(ids))
	for _, id := range ids {
		if u, ok := parseID(id); ok {
			out = append(out, u)
		}
	}
	return out
}

func date(t time.Time) pgtype.Date { return pgtype.Date{Time: t, Valid: true} }

func ts(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

func text(s *string) pgtype.Text {
	if s == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *s, Valid: true}
}

func optText(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	return &t.String
}

func optTime(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	return new(t.Time.UTC())
}

func optUUID(u pgtype.UUID) *string {
	if !u.Valid {
		return nil
	}
	return new(u.String())
}

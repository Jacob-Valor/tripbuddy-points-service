// Package pgrepo implements report.Store with pgx and sqlc (reportdb, from db/queries/report.sql).
package pgrepo

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
	"github.com/paperplanehq/tripbuddy-points-service/internal/report"
	"github.com/paperplanehq/tripbuddy-points-service/internal/report/pgrepo/reportdb"
)

type Store struct{ q *reportdb.Queries }

var (
	_ report.Store          = (*Store)(nil)
	_ report.StatementStore = (*Store)(nil)
)

func New(pool *pgxpool.Pool) *Store { return &Store{q: reportdb.New(pool)} }

func ts(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

// SponsorMoves is one statement, so held and the month's lines come from one snapshot.
func (s *Store) SponsorMoves(ctx context.Context, funder string, start, end time.Time) (report.StatementMoves, error) {
	r, err := s.q.SponsorMoves(ctx, reportdb.SponsorMovesParams{Funder: funder, StartAt: ts(start), EndAt: ts(end)})
	if err != nil {
		return report.StatementMoves{}, pgutil.Busy(ctx, err)
	}
	return report.StatementMoves{HeldAtStart: r.HeldAtStart, HeldAtEnd: r.HeldAtEnd, Given: r.Given, Returned: r.Returned,
		Redeemed: r.Redeemed, Expired: r.Expired, TakenBack: r.TakenBack, Others: r.Others}, nil
}

func date(t time.Time) pgtype.Date { return pgtype.Date{Time: t, Valid: true} }

func (s *Store) Movement(ctx context.Context, t0, t1 time.Time) (report.Movement, error) {
	r, err := s.q.ReportMovement(ctx, reportdb.ReportMovementParams{T0: ts(t0), T1: ts(t1)})
	if err != nil {
		return report.Movement{}, pgutil.Busy(ctx, err)
	}
	return report.Movement{
		Opening: r.Opening, EarnedDaily: r.EarnedDaily, EarnedCreate: r.EarnedCreate, EarnedVisit: r.EarnedVisit,
		EarnedPlay: r.EarnedPlay, EarnedAdmin: r.EarnedAdmin, Refunded: r.Refunded, Spent: r.Spent,
		TakenBack: r.TakenBack, AdminDebits: r.AdminDebits, Expired: r.Expired, Closing: r.Closing,
		ClosingLocked: r.ClosingLocked, WrittenOff: r.WrittenOff,
	}, nil
}

func (s *Store) Funders(ctx context.Context, t1 time.Time) ([]report.Funder, error) {
	rows, err := s.q.ReportFunders(ctx, ts(t1))
	if err != nil {
		return nil, pgutil.Busy(ctx, err)
	}
	out := make([]report.Funder, 0, len(rows))
	for _, r := range rows {
		out = append(out, report.Funder{FundedBy: r.FundedBy, NetCredits: r.NetCredits})
	}
	return out, nil
}

func (s *Store) CacheAndExpiry(ctx context.Context, now time.Time) (int64, int64, error) {
	r, err := s.q.ReportCacheAndExpiry(ctx, ts(now))
	return r.CacheDifference, r.ExpiringWithin3Months, pgutil.Busy(ctx, err)
}

func (s *Store) VendorPayables(ctx context.Context, month, t1 time.Time) (report.VendorPayables, error) {
	r, err := s.q.ReportVendorPayables(ctx, reportdb.ReportVendorPayablesParams{Month: date(month), T1: ts(t1)})
	if err != nil {
		return report.VendorPayables{}, pgutil.Busy(ctx, err)
	}
	return report.VendorPayables{Opening: r.Opening, Owed: r.Owed, Paid: r.Paid, Refunded: r.Refunded, Closing: r.Closing,
		Held: r.Held, Unposted: r.Unposted}, nil
}

func (s *Store) Save(ctx context.Context, r report.Run) (report.Run, error) {
	_, err := s.q.InsertReportRun(ctx, reportdb.InsertReportRunParams{
		Month: date(r.Month), Csv: r.CSV, Sha256: r.SHA256, Rows: int32(r.Rows), //nolint:gosec // a few dozen rows
		Closing: r.Closing, Difference: r.Difference, Alert: r.Alert, CreatedAt: ts(r.CreatedAt), CreatedBy: r.CreatedBy,
	})
	if errors.Is(err, pgx.ErrNoRows) { // ON CONFLICT DO NOTHING: another run stored this month first
		stored, _, err := s.Get(ctx, r.Month)
		return stored, err
	}
	return r, pgutil.Busy(ctx, err)
}

func (s *Store) Get(ctx context.Context, month time.Time) (report.Run, bool, error) {
	r, err := s.q.GetReportRun(ctx, date(month))
	if errors.Is(err, pgx.ErrNoRows) {
		return report.Run{}, false, nil
	}
	if err != nil {
		return report.Run{}, false, pgutil.Busy(ctx, err)
	}
	return report.Run{Month: r.Month.Time, CSV: r.Csv, SHA256: r.Sha256, Rows: int(r.Rows), Closing: r.Closing,
		Difference: r.Difference, Alert: r.Alert, CreatedAt: r.CreatedAt.Time.UTC(), CreatedBy: r.CreatedBy}, true, nil
}

// List returns stored runs without their CSV, newest first.
func (s *Store) List(ctx context.Context) ([]report.Run, error) {
	rows, err := s.q.ListReportRuns(ctx)
	if err != nil {
		return nil, pgutil.Busy(ctx, err)
	}
	out := make([]report.Run, 0, len(rows))
	for _, r := range rows {
		out = append(out, report.Run{Month: r.Month.Time, SHA256: r.Sha256, Rows: int(r.Rows), Closing: r.Closing,
			Difference: r.Difference, Alert: r.Alert, CreatedAt: r.CreatedAt.Time.UTC(), CreatedBy: r.CreatedBy})
	}
	return out, nil
}

var _ report.FarmingStore = (*Store)(nil)

// FarmingPairs reads the weekly farming report's (user, vendor) pairs (Spec D.8).
func (s *Store) FarmingPairs(ctx context.Context, from, to time.Time, minTotal, minSharePercent int64) ([]report.FarmingPair, error) {
	rows, err := s.q.FarmingPairs(ctx, reportdb.FarmingPairsParams{FromAt: ts(from), ToAt: ts(to), MinTotal: minTotal, MinSharePercent: minSharePercent})
	if err != nil {
		return nil, pgutil.Busy(ctx, err)
	}
	out := make([]report.FarmingPair, len(rows))
	for i, r := range rows {
		out[i] = report.FarmingPair{UserID: r.UserID, VendorID: r.VendorID, Redemptions: r.Redemptions, UserRedemptions: r.UserRedemptions,
			OnStaffList: r.OnStaffList}
	}
	return out, nil
}

// LinkedAccounts reads the users who share a phone or device id with users.
func (s *Store) LinkedAccounts(ctx context.Context, users []string) ([]report.LinkedAccount, error) {
	rows, err := s.q.FarmingLinkedAccounts(ctx, users)
	if err != nil {
		return nil, pgutil.Busy(ctx, err)
	}
	out := make([]report.LinkedAccount, len(rows))
	for i, r := range rows {
		out[i] = report.LinkedAccount{UserID: r.UserID, LinkedUserID: r.LinkedUserID, SamePhone: r.SamePhone, SameDevice: r.SameDevice,
			StaffVendors: r.StaffVendors}
	}
	return out, nil
}

package pgrepo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo/ledgerdb"
)

// Reviews (migration 00051, intent 0050).

func (t txRepo) Review(ctx context.Context, reviewID string) (ledger.Review, bool, error) {
	return oneReview(t.q.GetReview(ctx, reviewID))
}

func (t txRepo) LockReview(ctx context.Context, reviewID string) (ledger.Review, bool, error) {
	return oneReview(t.q.LockReview(ctx, reviewID))
}

func (r reader) Review(ctx context.Context, reviewID string) (ledger.Review, bool, error) {
	return oneReview(r.q.GetReview(ctx, reviewID))
}

func (r reader) ReviewQueue(ctx context.Context, q ledger.ReviewQueueQuery) ([]ledger.Review, error) {
	n, err := int4(q.Limit)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.ReviewQueue(ctx, ledgerdb.ReviewQueueParams{Kind: q.Kind, RowLimit: n,
		FlaggedDue: interval(q.FlaggedDueAfter), SpotCheckDue: interval(q.SpotCheckDueAfter)})
	if err != nil {
		return nil, err
	}
	out := make([]ledger.Review, len(rows))
	for i, row := range rows {
		out[i] = toReview(row)
	}
	return out, nil
}

func (t txRepo) InsertReview(ctx context.Context, r ledger.Review) error {
	ints, err := int4s(r.Stars, r.TextLength, r.PhotoCount, r.VideoCount, r.Points, r.Paid)
	if err != nil {
		return err
	}
	p := ledgerdb.InsertReviewParams{
		ReviewID: r.ReviewID, UserID: r.UserID, PlaceID: text(r.PlaceID), VendorID: text(r.VendorID),
		WrittenAt: ts(r.WrittenAt), ActionDay: date(r.ActionDay), Stars: int16(ints[0]), TextLength: ints[1], //nolint:gosec // stars is 0..5 (validated)
		TextSha256: text(r.TextSHA256), PhotoCount: ints[2], VideoCount: ints[3], Visited: r.Visited,
		Qualified: r.Qualified, Points: ints[4], Outcome: r.Outcome, Status: r.Status, Flags: r.Flags,
		SpotCheck: r.SpotCheck, QueuedAt: optTS(r.QueuedAt), EntryID: optInt8(r.EntryID), Paid: ints[5], EventID: r.EventID,
	}
	if p.Flags == nil {
		p.Flags = []string{}
	}
	if err := t.q.InsertReview(ctx, p); err != nil {
		return err
	}
	if len(r.Media) == 0 {
		return nil
	}
	return t.q.InsertReviewMedia(ctx, ledgerdb.InsertReviewMediaParams{UserID: r.UserID, ReviewID: r.ReviewID, Hashes: r.Media})
}

func (t txRepo) UpdateReview(ctx context.Context, r ledger.Review) error {
	ints, err := int4s(r.Paid, r.TakenBack, r.WrittenOff)
	if err != nil {
		return err
	}
	n, err := t.q.UpdateReview(ctx, ledgerdb.UpdateReviewParams{
		ReviewID: r.ReviewID, Outcome: r.Outcome, Status: r.Status, SpotCheckedAt: optTS(r.SpotCheckedAt),
		EntryID: optInt8(r.EntryID), Paid: ints[0], TakenBack: ints[1], WrittenOff: ints[2],
		DecidedBy: text(r.DecidedBy), DecidedAt: optTS(r.DecidedAt), DecisionReason: text(r.DecisionReason),
	})
	if err == nil && n != 1 {
		err = fmt.Errorf("review %s: %d rows updated", r.ReviewID, n)
	}
	return err
}

func (t txRepo) ReviewSlots(ctx context.Context, userID string, day time.Time, placeID string, from, to time.Time) (int, bool, error) {
	row, err := t.q.ReviewSlots(ctx, ledgerdb.ReviewSlotsParams{
		UserID: userID, ActionDay: date(day), PlaceID: text(placeID), PlaceFrom: ts(from), PlaceTo: ts(to),
	})
	return int(row.OnDay), row.PlaceReviewed, err
}

func (t txRepo) ReviewTextUsed(ctx context.Context, reviewID, textSHA256 string, from, to time.Time) (bool, error) {
	return t.q.ReviewTextUsed(ctx, ledgerdb.ReviewTextUsedParams{
		TextSha256: text(textSHA256), ReviewID: reviewID, FromAt: ts(from), ToAt: ts(to),
	})
}

func (t txRepo) ReviewMediaUsed(ctx context.Context, userID, reviewID string, hashes []string) (bool, error) {
	return t.q.ReviewMediaUsed(ctx, ledgerdb.ReviewMediaUsedParams{UserID: userID, Hashes: hashes, ReviewID: reviewID})
}

func (t txRepo) ActiveVendorStaff(ctx context.Context, vendorID, userID string) (bool, error) {
	return t.q.ActiveVendorStaff(ctx, ledgerdb.ActiveVendorStaffParams{VendorID: vendorID, UserID: userID})
}

func oneReview(row ledgerdb.Review, err error) (ledger.Review, bool, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return ledger.Review{}, false, nil
	}
	if err != nil {
		return ledger.Review{}, false, err
	}
	return toReview(row), true, nil
}

func toReview(r ledgerdb.Review) ledger.Review {
	out := ledger.Review{
		ReviewID: r.ReviewID, UserID: r.UserID, PlaceID: r.PlaceID.String, VendorID: r.VendorID.String,
		WrittenAt: r.WrittenAt.Time.UTC(), ActionDay: r.ActionDay.Time, Stars: int(r.Stars), TextLength: int(r.TextLength),
		TextSHA256: r.TextSha256.String, PhotoCount: int(r.PhotoCount), VideoCount: int(r.VideoCount), Visited: r.Visited,
		Qualified: r.Qualified, Points: int(r.Points), Outcome: r.Outcome, Status: r.Status, Flags: r.Flags,
		SpotCheck: r.SpotCheck, SpotCheckedAt: optTime(r.SpotCheckedAt), QueuedAt: optTime(r.QueuedAt),
		Paid: int(r.Paid), TakenBack: int(r.TakenBack), WrittenOff: int(r.WrittenOff), DecidedBy: r.DecidedBy.String,
		DecidedAt: optTime(r.DecidedAt), DecisionReason: r.DecisionReason.String, EventID: r.EventID,
	}
	if out.Flags == nil {
		out.Flags = []string{}
	}
	if r.EntryID.Valid {
		id := r.EntryID.Int64
		out.EntryID = &id
	}
	return out
}

func text(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }

func optTS(t *time.Time) pgtype.Timestamptz {
	if t == nil {
		return pgtype.Timestamptz{}
	}
	return ts(*t)
}

func optInt8(v *int64) pgtype.Int8 {
	if v == nil {
		return pgtype.Int8{}
	}
	return pgtype.Int8{Int64: *v, Valid: true}
}

func int4s(vs ...int) ([]int32, error) {
	out := make([]int32, len(vs))
	for i, v := range vs {
		n, err := int4(v)
		if err != nil {
			return nil, err
		}
		out[i] = n
	}
	return out, nil
}

func interval(d time.Duration) pgtype.Interval {
	return pgtype.Interval{Microseconds: d.Microseconds(), Valid: true}
}

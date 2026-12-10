package ledger_test

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
)

// The review part of memRepo (intent 0050), as db/queries/ledger.sql.

func (m *memRepo) Review(_ context.Context, id string) (ledger.Review, bool, error) {
	r, ok := m.reviews[id]
	return r, ok, m.fail("Review")
}

func (m *memRepo) LockReview(ctx context.Context, id string) (ledger.Review, bool, error) {
	if err := m.fail("LockReview"); err != nil {
		return ledger.Review{}, false, err
	}
	return m.Review(ctx, id)
}

func (m *memRepo) InsertReview(_ context.Context, r ledger.Review) error {
	if err := m.fail("InsertReview"); err != nil {
		return err
	}
	if _, ok := m.reviews[r.ReviewID]; ok {
		return errFail // primary key
	}
	m.mediaIn[r.ReviewID] = slices.Clone(r.Media)
	for _, h := range r.Media {
		if _, ok := m.media[r.UserID+"|"+h]; !ok {
			m.media[r.UserID+"|"+h] = r.ReviewID
		}
	}
	r.Media = nil
	m.reviews[r.ReviewID] = r
	return nil
}

func (m *memRepo) UpdateReview(_ context.Context, r ledger.Review) error {
	if err := m.fail("UpdateReview"); err != nil {
		return err
	}
	old, ok := m.reviews[r.ReviewID]
	if !ok {
		return errFail
	}
	old.Outcome, old.Status, old.SpotCheckedAt, old.EntryID = r.Outcome, r.Status, r.SpotCheckedAt, r.EntryID
	old.Paid, old.TakenBack, old.WrittenOff = r.Paid, r.TakenBack, r.WrittenOff
	old.DecidedBy, old.DecidedAt, old.DecisionReason = r.DecidedBy, r.DecidedAt, r.DecisionReason
	m.reviews[r.ReviewID] = old
	return nil
}

func (m *memRepo) ReviewSlots(_ context.Context, userID string, day time.Time, placeID string, from, to time.Time) (int, bool, error) {
	n, place := 0, false
	for _, r := range m.reviews {
		if r.UserID != userID || !r.Qualified {
			continue
		}
		if r.ActionDay.Equal(day) {
			n++
		}
		if r.PlaceID == placeID && r.WrittenAt.After(from) && r.WrittenAt.Before(to) {
			place = true
		}
	}
	return n, place, m.fail("ReviewSlots")
}

func (m *memRepo) ReviewTextUsed(_ context.Context, reviewID, hash string, from, to time.Time) (bool, error) {
	for _, r := range m.reviews {
		if r.ReviewID != reviewID && r.TextSHA256 == hash && r.WrittenAt.After(from) && r.WrittenAt.Before(to) {
			return true, nil
		}
	}
	return false, m.fail("ReviewTextUsed")
}

func (m *memRepo) ReviewMediaUsed(_ context.Context, userID, reviewID string, hashes []string) (bool, error) {
	for k, id := range m.media {
		u, h, _ := strings.Cut(k, "|")
		if u == userID && id != reviewID && slices.Contains(hashes, h) {
			return true, nil
		}
	}
	return false, m.fail("ReviewMediaUsed")
}

func (m *memRepo) ActiveVendorStaff(_ context.Context, vendorID, userID string) (bool, error) {
	return m.staff[vendorID+"|"+userID], m.fail("ActiveVendorStaff")
}

func (m *memRepo) ReviewQueue(_ context.Context, q ledger.ReviewQueueQuery) ([]ledger.Review, error) {
	var out []ledger.Review
	for _, r := range m.reviews {
		if k := r.Queue(); k != "" && (q.Kind == "" || q.Kind == k) {
			out = append(out, r)
		}
	}
	due := earn.ReviewSettings{FlaggedDueAfter: q.FlaggedDueAfter, SpotCheckDueAfter: q.SpotCheckDueAfter}
	slices.SortFunc(out, func(a, b ledger.Review) int {
		if c := a.Due(due).Compare(*b.Due(due)); c != 0 {
			return c
		}
		return strings.Compare(a.ReviewID, b.ReviewID)
	})
	if len(out) > q.Limit {
		out = out[:q.Limit]
	}
	return out, m.fail("ReviewQueue")
}

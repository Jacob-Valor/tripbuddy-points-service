package ledger_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
)

// TestReviewDue: a flagged item is due 48 h after it was queued, a spot-check item 5 days after the
// review was written (Spec §4.4); overdue strictly after the due time; nothing outside the queue.
func TestReviewDue(t *testing.T) {
	queued, checked := written.Add(2*time.Hour), written.Add(time.Hour)
	flaggedRow := ledger.Review{ReviewID: "f", Status: ledger.ReviewFlagged, WrittenAt: written, QueuedAt: &queued}
	spotRow := ledger.Review{ReviewID: "s", Status: ledger.ReviewApproved, SpotCheck: true, WrittenAt: written, QueuedAt: &queued}
	flagDue, spotDue := queued.Add(48*time.Hour), written.Add(5*24*time.Hour)
	for _, tc := range []struct {
		name    string
		row     func() ledger.Review
		now     time.Time
		due     *time.Time
		overdue bool
	}{
		{"flagged before due", func() ledger.Review { return flaggedRow }, flagDue.Add(-time.Second), &flagDue, false},
		{"flagged exactly at due", func() ledger.Review { return flaggedRow }, flagDue, &flagDue, false},
		{"flagged past due", func() ledger.Review { return flaggedRow }, flagDue.Add(time.Nanosecond), &flagDue, true},
		{"flagged without queued_at", func() ledger.Review { r := flaggedRow; r.QueuedAt = nil; return r }, flagDue.Add(time.Hour), nil, false},
		{"spot-check before due", func() ledger.Review { return spotRow }, spotDue.Add(-time.Second), &spotDue, false},
		{"spot-check exactly at due", func() ledger.Review { return spotRow }, spotDue, &spotDue, false},
		{"spot-check past due", func() ledger.Review { return spotRow }, spotDue.Add(time.Nanosecond), &spotDue, true},
		{"spot-check done", func() ledger.Review { r := spotRow; r.SpotCheckedAt = &checked; return r }, spotDue.Add(time.Hour), nil, false},
		{"approved, not sampled", func() ledger.Review { r := spotRow; r.SpotCheck = false; return r }, spotDue.Add(time.Hour), nil, false},
		{"rejected", func() ledger.Review { r := flaggedRow; r.Status = ledger.ReviewRejected; return r }, flagDue.Add(time.Hour), nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.row().WithDue(earn.DefaultReview, tc.now)
			if (got.DueAt == nil) != (tc.due == nil) || (got.DueAt != nil && !got.DueAt.Equal(*tc.due)) || got.Overdue != tc.overdue {
				t.Errorf("due %v overdue %v, want %v %v", got.DueAt, got.Overdue, tc.due, tc.overdue)
			}
		})
	}
}

// TestReviewsSortedByDue: the staff list is earliest due first across both kinds, each item with its
// due time and overdue flag; one review read by id carries them too.
func TestReviewsSortedByDue(t *testing.T) {
	now := written.Add(10 * 24 * time.Hour)
	repo := newMemRepo()
	q1, q2 := now.Add(-time.Hour), now.Add(-50*time.Hour)
	add := func(r ledger.Review) { repo.reviews[r.ReviewID] = r }
	add(ledger.Review{ReviewID: "a-flagged-new", Status: ledger.ReviewFlagged, WrittenAt: q1, QueuedAt: &q1})                                           // due now+47h
	add(ledger.Review{ReviewID: "b-flagged-old", Status: ledger.ReviewFlagged, WrittenAt: q2, QueuedAt: &q2})                                           // due now-2h
	add(ledger.Review{ReviewID: "c-spot-soon", Status: ledger.ReviewApproved, SpotCheck: true, WrittenAt: now.Add(-119 * time.Hour), QueuedAt: &q1})    // due now+1h
	add(ledger.Review{ReviewID: "d-spot-late", Status: ledger.ReviewApproved, SpotCheck: true, WrittenAt: now.Add(-6 * 24 * time.Hour), QueuedAt: &q1}) // due now-1d
	add(ledger.Review{ReviewID: "e-refused", Status: ledger.ReviewRefused, WrittenAt: q2})
	svc := svcAt(repo, nil, now)
	list, err := svc.Reviews(context.Background(), ledger.ReviewFilter{})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	var overdue []bool
	for _, r := range list {
		ids, overdue = append(ids, r.ReviewID), append(overdue, r.Overdue)
		if r.DueAt == nil {
			t.Errorf("%s has no due time", r.ReviewID)
		}
	}
	if want := []string{"d-spot-late", "b-flagged-old", "c-spot-soon", "a-flagged-new"}; !slices.Equal(ids, want) {
		t.Errorf("order %v, want %v", ids, want)
	}
	if want := []bool{true, true, false, false}; !slices.Equal(overdue, want) {
		t.Errorf("overdue %v, want %v", overdue, want)
	}
	r, err := svc.ReviewByID(context.Background(), "b-flagged-old")
	if err != nil || r.DueAt == nil || !r.DueAt.Equal(q2.Add(48*time.Hour)) || !r.Overdue {
		t.Errorf("by id = %v %v (%v)", r.DueAt, r.Overdue, err)
	}
	if r, err := svc.ReviewByID(context.Background(), "e-refused"); err != nil || r.DueAt != nil || r.Overdue {
		t.Errorf("refused by id = %v %v (%v)", r.DueAt, r.Overdue, err)
	}
}

package pgrepo_test

import (
	"context"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/monitor"
	"github.com/paperplanehq/tripbuddy-points-service/internal/monitor/pgrepo"
)

// TestReviewQueueMetric: the monitor (points_app) reads the oldest pending review queue item through
// v_review_queue: flagged reviews and sampled approved reviews not yet checked; decided ones drop out.
func TestReviewQueueMetric(t *testing.T) {
	d := setup(t, "pgrepo_review_queue")
	ctx := context.Background()
	now := lao(2026, 11, 23, 10, 0)
	m, err := pgrepo.New(d.app).Metrics(ctx, monitor.Default, now)
	if err != nil || !m.ReviewQueueOldest.IsZero() || m.ReviewQueuePending != 0 {
		t.Fatalf("empty: %+v %v", m.ReviewQueueOldest, err)
	}
	insert := func(id, status string, spot bool, checked *time.Time, queued *time.Time) {
		t.Helper()
		outcome := "held_for_review"
		if status != "flagged" {
			outcome = "awarded"
		}
		if _, err := d.owner.Exec(ctx, `INSERT INTO reviews (review_id, user_id, place_id, written_at, action_day, stars, text_length,
			photo_count, video_count, visited, qualified, points, outcome, status, spot_check, spot_checked_at, queued_at, event_id)
			VALUES ($1, 'u', 'pl-'||$1, $2, '2026-11-21', 5, 0, 0, 0, false, true, 5, $3, $4, $5, $6, $7, 'ev-'||$1)`,
			id, now.Add(-50*time.Hour), outcome, status, spot, checked, queued); err != nil {
			t.Fatal(err)
		}
	}
	old, newer, checked := now.Add(-40*time.Hour), now.Add(-2*time.Hour), now.Add(-time.Hour)
	insert("flagged-old", "flagged", false, nil, &old)
	insert("spot-new", "approved", true, nil, &newer)
	insert("spot-done", "approved", true, &checked, &old)
	insert("rejected", "rejected", false, nil, &old)
	insert("approved", "approved", false, nil, nil)
	m, err = pgrepo.New(d.app).Metrics(ctx, monitor.Default, now)
	if err != nil || !m.ReviewQueueOldest.Equal(old) || m.ReviewQueuePending != 2 {
		t.Fatalf("queue: oldest %v pending %d (%v)", m.ReviewQueueOldest, m.ReviewQueuePending, err)
	}
	found := false
	for _, b := range monitor.Default.Evaluate(now, m).Breaches {
		found = found || b.Rule == monitor.RuleReviewQueueOld
	}
	if !found {
		t.Error("no review_queue_old breach at 40 h")
	}
}

// TestReviewDueMetrics: v_review_queue carries written_at (00040); the monitor counts flagged items
// queued more than 48 h ago and spot-check items written more than 5 days ago, strictly, and raises
// review_escalated and review_spotcheck_late.
func TestReviewDueMetrics(t *testing.T) {
	d := setup(t, "pgrepo_review_due")
	ctx := context.Background()
	now := lao(2026, 11, 23, 10, 0)
	insert := func(id, status string, spot bool, checked *time.Time, written, queued time.Time) {
		t.Helper()
		outcome := "held_for_review"
		if status != "flagged" {
			outcome = "awarded"
		}
		if _, err := d.owner.Exec(ctx, `INSERT INTO reviews (review_id, user_id, place_id, written_at, action_day, stars, text_length,
			photo_count, video_count, visited, qualified, points, outcome, status, spot_check, spot_checked_at, queued_at, event_id)
			VALUES ($1, 'u', 'pl-'||$1, $2, '2026-11-17', 5, 0, 0, 0, false, true, 5, $3, $4, $5, $6, $7, 'ev-'||$1)`,
			id, written, outcome, status, spot, checked, queued); err != nil {
			t.Fatal(err)
		}
	}
	due48, due5d, checked := now.Add(-48*time.Hour), now.AddDate(0, 0, -5), now.Add(-time.Hour)
	insert("flagged-at-due", "flagged", false, nil, due48, due48)
	insert("flagged-past", "flagged", false, nil, due48, due48.Add(-time.Second))
	insert("flagged-past-2", "flagged", false, nil, due48, due48.Add(-time.Hour))
	insert("spot-at-due", "approved", true, nil, due5d, due5d)
	insert("spot-past", "approved", true, nil, due5d.Add(-time.Second), now.Add(-time.Hour))
	insert("spot-checked", "approved", true, &checked, due5d.Add(-time.Hour), due5d.Add(-time.Hour))
	m, err := pgrepo.New(d.app).Metrics(ctx, monitor.Default, now)
	if err != nil {
		t.Fatal(err)
	}
	if !m.ReviewFlaggedOldest.Equal(due48.Add(-time.Hour)) || m.ReviewEscalated != 2 {
		t.Errorf("flagged: oldest %v escalated %d", m.ReviewFlaggedOldest, m.ReviewEscalated)
	}
	if !m.ReviewSpotCheckOldest.Equal(due5d.Add(-time.Second)) || m.ReviewSpotCheckLate != 1 {
		t.Errorf("spot-check: oldest %v late %d", m.ReviewSpotCheckOldest, m.ReviewSpotCheckLate)
	}
	raised := map[string]bool{}
	for _, b := range monitor.Default.Evaluate(now, m).Breaches {
		raised[b.Rule] = true
	}
	if !raised[monitor.RuleReviewEscalated] || !raised[monitor.RuleReviewSpotCheckLate] {
		t.Errorf("raised %v", raised)
	}
	// One second earlier the items one second past due are exactly at due: not counted.
	m, err = pgrepo.New(d.app).Metrics(ctx, monitor.Default, now.Add(-time.Second))
	if err != nil || m.ReviewEscalated != 1 || m.ReviewSpotCheckLate != 0 {
		t.Errorf("one second earlier: escalated %d late %d (%v)", m.ReviewEscalated, m.ReviewSpotCheckLate, err)
	}
}

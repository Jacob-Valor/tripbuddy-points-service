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

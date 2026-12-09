package staff_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/audit"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
	"github.com/paperplanehq/tripbuddy-points-service/internal/review"
)

// reviewsFake is the review queue's ledger and transaction: the real review.Service runs on it.
type reviewsFake struct {
	decided []ledger.ReviewDecision
	audits  []audit.Entry
	filter  ledger.ReviewFilter
	err     error
}

func (f *fake) reviewsOrNew() *review.Service {
	if f.reviews == nil {
		f.reviews = &reviewsFake{}
	}
	return review.NewService(f.reviews, f.reviews, func() time.Time { return now })
}

func (r *reviewsFake) Reviews(_ context.Context, f ledger.ReviewFilter) ([]ledger.Review, error) {
	r.filter = f
	return []ledger.Review{{ReviewID: "r1", UserID: "u1", Status: ledger.ReviewFlagged, Flags: []string{"photo_reused"}, QueuedAt: &now, ActionDay: now,
		DueAt: &now, Overdue: true}}, r.err
}

func (r *reviewsFake) ReviewByID(_ context.Context, id string) (ledger.Review, error) {
	author, ok := map[string]string{"r1": "u1", "r-own": "u-own", "r-sub": "staff-b"}[id]
	if !ok {
		return ledger.Review{}, apperr.New(apperr.NotFound, ledger.CodeReviewNotFound, "Review not found")
	}
	return ledger.Review{ReviewID: id, UserID: author, Status: ledger.ReviewApproved}, nil
}

func (r *reviewsFake) ReviewPaused(context.Context) (bool, error) { return false, nil }

func (r *reviewsFake) InTx(_ context.Context, fn func(review.Tx) error) error { return fn(r) }

func (r *reviewsFake) Decide(_ context.Context, d ledger.ReviewDecision) (ledger.ReviewDecided, error) {
	if r.err != nil {
		return ledger.ReviewDecided{}, r.err
	}
	r.decided = append(r.decided, d)
	after := ledger.Review{ReviewID: d.ReviewID, Status: ledger.ReviewApproved, ActionDay: now}
	return ledger.ReviewDecided{After: after, Queue: ledger.QueueFlagged, Outcome: "awarded", Amount: 40}, nil
}

func (r *reviewsFake) Audit(_ context.Context, e audit.Entry) error {
	r.audits = append(r.audits, e)
	return nil
}

// TestReviewQueueRoutes: bp.read lists and reads; bp.adjust with a fresh sign-in decides, as the
// token's subject, with an audit row, never on their own review; a rejection needs a reason;
// errors keep their codes.
func TestReviewQueueRoutes(t *testing.T) {
	f := &fake{reviews: &reviewsFake{}}
	h := newRouter(f)
	if code, env := call(t, h, http.MethodGet, "/api/v1/admin/reviews?kind=flagged&limit=5", "reader", ""); code != http.StatusOK {
		t.Fatalf("list as reader: %d %v", code, env)
	} else if items := env["data"].([]any); len(items) != 1 || items[0].(map[string]any)["queue"] != "flagged" ||
		items[0].(map[string]any)["overdue"] != true || items[0].(map[string]any)["due_at"] == nil ||
		f.reviews.filter != (ledger.ReviewFilter{Kind: "flagged", Limit: 5}) {
		t.Errorf("list = %v, filter %+v", env["data"], f.reviews.filter)
	}
	if code, _ := call(t, h, http.MethodGet, "/api/v1/admin/reviews?limit=x", "reader", ""); code != http.StatusUnprocessableEntity {
		t.Errorf("bad limit: %d", code)
	}
	if code, _ := call(t, h, http.MethodGet, "/api/v1/admin/reviews/r1", "reader", ""); code != http.StatusOK {
		t.Errorf("get: %d", code)
	}
	if code, env := call(t, h, http.MethodGet, "/api/v1/admin/reviews/nope", "reader", ""); code != http.StatusNotFound || errCode(env) != ledger.CodeReviewNotFound {
		t.Errorf("get unknown: %d %v", code, env)
	}
	if code, _ := call(t, h, http.MethodPost, "/api/v1/admin/reviews/r1/approve", "reader", ""); code != http.StatusForbidden {
		t.Errorf("approve as reader: %d", code)
	}
	// Step-up, as every staff approve and reject: bp.adjust without a fresh sign-in is refused.
	for _, path := range []string{"/api/v1/admin/reviews/r1/approve", "/api/v1/admin/reviews/r1/reject"} {
		if code, env := call(t, h, http.MethodPost, path, "adjuster", `{"reason":"copied text"}`); code != http.StatusForbidden ||
			errCode(env) != "STEP_UP_REQUIRED" {
			t.Errorf("%s without step-up: %d %v", path, code, env)
		}
	}
	if code, env := call(t, h, http.MethodPost, "/api/v1/admin/reviews/r1/approve", "full", ""); code != http.StatusOK ||
		env["data"].(map[string]any)["amount"] != float64(40) {
		t.Fatalf("approve: %d %v", code, env)
	}
	if code, env := call(t, h, http.MethodPost, "/api/v1/admin/reviews/r1/reject", "full", `{}`); code != http.StatusUnprocessableEntity ||
		errCode(env) != "REASON_REQUIRED" {
		t.Errorf("reject without reason: %d %v", code, env)
	}
	if code, _ := call(t, h, http.MethodPost, "/api/v1/admin/reviews/r1/reject", "full", `{"reason":"copied text"}`); code != http.StatusOK {
		t.Errorf("reject: %d", code)
	}
	if code, _ := call(t, h, http.MethodPost, "/api/v1/admin/reviews/r1/reject", "full", `{"reason":`); code != http.StatusUnprocessableEntity &&
		code != http.StatusBadRequest {
		t.Errorf("bad body: %d", code)
	}
	// Nobody decides their own review: its author is the token's sub or its app account (intent 0029).
	for _, c := range []struct{ token, id string }{{"approver", "r-sub"}, {"own-app", "r-own"}} {
		for _, op := range []string{"approve", "reject"} {
			code, env := call(t, h, http.MethodPost, "/api/v1/admin/reviews/"+c.id+"/"+op, c.token, `{"reason":"looks fine"}`)
			if code != http.StatusForbidden || errCode(env) != review.CodeSelfDecision {
				t.Errorf("%s %s %s: %d %v", c.token, op, c.id, code, env)
			}
		}
	}
	d, a := f.reviews.decided, f.reviews.audits
	if len(d) != 2 || !d[0].Approve || d[0].Actor != "staff-a" || d[0].Reason != review.DefaultApproveReason || d[1].Approve || d[1].Reason != "copied text" {
		t.Fatalf("decisions = %+v", d)
	}
	if len(a) != 2 || a[0].Action != review.ActionApproved || a[1].Action != review.ActionRejected || a[1].SubjectID != "r1" ||
		a[1].SubjectType != "review" || a[1].Actor != "staff-a" || !a[1].At.Equal(now) {
		t.Errorf("audits = %+v", a)
	}
	f.reviews.err = apperr.New(apperr.Conflict, ledger.CodeReviewNotInQueue, "This review is not waiting for a decision")
	if code, env := call(t, h, http.MethodPost, "/api/v1/admin/reviews/r1/approve", "full", ""); code != http.StatusConflict ||
		errCode(env) != ledger.CodeReviewNotInQueue {
		t.Errorf("not queued: %d %v", code, env)
	}
	if code, _ := call(t, h, http.MethodGet, "/api/v1/admin/reviews", "reader", ""); code != http.StatusConflict {
		t.Errorf("list error: %d", code)
	}
}

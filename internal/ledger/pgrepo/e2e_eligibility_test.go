package pgrepo_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
)

func signedEarningEvent(eventID, userID string, canEarn bool, reason string, version int64, occurred time.Time) *http.Request {
	return signedBody(eventID, fmt.Sprintf(`{"event_id":%q,"type":%q,"occurred_at":%q,"data":{"user_id":%q,"can_earn":%t,"reason":%q,"version":%d}}`,
		eventID, ledger.EventUserEarningChanged, occurred.UTC().Format(time.RFC3339), userID, canEarn, reason, version))
}

type eligibilityRow struct {
	canEarn bool
	reason  string
	version int64
	eventID string
}

func eligibility(t *testing.T, userID string) (eligibilityRow, bool) {
	t.Helper()
	var e eligibilityRow
	err := pool.QueryRow(context.Background(), `SELECT can_earn, reason, version, event_id FROM earn_eligibility WHERE user_id = $1`, userID).
		Scan(&e.canEarn, &e.reason, &e.version, &e.eventID)
	if errors.Is(err, pgx.ErrNoRows) {
		return e, false
	}
	if err != nil {
		t.Fatal(err)
	}
	return e, true
}

// TestHTTPNotEligibleRefusesEarn: signed user.earning_changed through the real router, as
// points_app. No row → earns; can_earn=false → post refused (not_eligible, decided, no entry);
// replay and reuse of the event_id; an older or equal re-enable is stale; a newer one lets later
// posts earn; the refused post is never paid.
func TestHTTPNotEligibleRefusesEarn(t *testing.T) {
	requireDB(t)
	h := router(appPool(t))
	u := user(t)
	at := time.Now().Add(-time.Minute)

	if res := eventResult(t, h, signedPost(u, u+":e0", "p0", at)); res.Outcome != earn.OutcomeAwarded {
		t.Fatalf("post with no eligibility row = %+v", res)
	}

	off := signedEarningEvent(u+":off", u, false, "vendor_member", 5, at)
	if res := eventResult(t, h, off); res.Outcome != ledger.OutcomeApplied || res.Amount != 0 || res.Duplicate {
		t.Fatalf("earning_changed = %+v", res)
	}
	if res := eventResult(t, h, signedEarningEvent(u+":off", u, false, "vendor_member", 5, at)); !res.Duplicate || res.Outcome != ledger.OutcomeApplied {
		t.Errorf("replay = %+v", res)
	}
	w, env := do(t, h, signedEarningEvent(u+":off", u, false, "vendor_member", 9, at))
	if w.Code != http.StatusUnprocessableEntity || env.Error.Code != "VALIDATION_ERROR" || env.Error.Message != "event_id reused with a different payload" {
		t.Errorf("reused event_id: %d %s", w.Code, w.Body)
	}
	if e, ok := eligibility(t, u); !ok || e.canEarn || e.reason != "vendor_member" || e.version != 5 || e.eventID != u+":off" {
		t.Fatalf("earn_eligibility = %+v (%v)", e, ok)
	}

	res := eventResult(t, h, signedPost(u, u+":e1", "p1", at))
	if res.Outcome != earn.OutcomeNotEligible || res.Amount != 0 || res.EntryID != nil {
		t.Fatalf("post = %+v", res)
	}
	var qualified bool
	var outcome string
	if err := pool.QueryRow(context.Background(),
		`SELECT qualified, outcome FROM post_decisions WHERE user_id = $1 AND post_id = 'p1'`, u).Scan(&qualified, &outcome); err != nil {
		t.Fatal(err)
	}
	if qualified || outcome != earn.OutcomeNotEligible {
		t.Errorf("post_decisions = qualified %v outcome %s", qualified, outcome)
	}

	for _, v := range []int64{4, 5} {
		res := eventResult(t, h, signedEarningEvent(fmt.Sprintf("%s:on%d", u, v), u, true, "none", v, at))
		if res.Outcome != ledger.OutcomeStaleVersion {
			t.Errorf("can_earn v%d after v5 = %+v, want stale_version", v, res)
		}
	}
	if res := eventResult(t, h, signedPost(u, u+":e2", "p2", at)); res.Outcome != earn.OutcomeNotEligible {
		t.Errorf("post after stale event = %+v", res)
	}

	if res := eventResult(t, h, signedEarningEvent(u+":on6", u, true, "none", 6, at)); res.Outcome != ledger.OutcomeApplied {
		t.Fatalf("can_earn v6 = %+v", res)
	}
	if e, _ := eligibility(t, u); !e.canEarn || e.reason != "none" || e.version != 6 {
		t.Fatalf("earn_eligibility after re-enable = %+v", e)
	}
	if res := eventResult(t, h, signedPost(u, u+":e3", "p1", at)); res.Outcome != earn.OutcomeAlreadyProcessed || res.Amount != 0 {
		t.Errorf("refused post re-sent = %+v, want already_processed", res)
	}
	if res := eventResult(t, h, signedPost(u, u+":e4", "p3", at)); res.Outcome != earn.OutcomeAwarded {
		t.Errorf("post after re-enable = %+v", res)
	}
	if n := entries(t, u); n != 2 {
		t.Errorf("entries = %d, want 2 (before and after the refusal)", n)
	}
}

// TestHTTPBannedBeforeNotEligible: a banned author who also may not earn gets user_banned.
func TestHTTPBannedBeforeNotEligible(t *testing.T) {
	requireDB(t)
	h := router(appPool(t))
	u := user(t)
	at := time.Now().Add(-time.Minute)
	if res := eventResult(t, h, signedEarningEvent(u+":off", u, false, "staff_account", 1, at)); res.Outcome != ledger.OutcomeApplied {
		t.Fatalf("earning_changed = %+v", res)
	}
	if res := eventResult(t, h, signedUserEvent(u+":ban", ledger.EventUserBanned, u, 2, at)); res.Outcome != ledger.OutcomeApplied {
		t.Fatalf("ban = %+v", res)
	}
	if res := eventResult(t, h, signedPost(u, u+":e1", "p1", at)); res.Outcome != earn.OutcomeUserBanned {
		t.Errorf("post = %+v, want user_banned", res)
	}
}

// TestEarnEligibilityChecks: the columns refuse a version below 1 and an unknown reason.
func TestEarnEligibilityChecks(t *testing.T) {
	requireDB(t)
	for name, q := range map[string]string{
		"version 0":      `INSERT INTO earn_eligibility (user_id, can_earn, reason, version, event_id, updated_at) VALUES ($1, false, 'none', 0, 'e', now())`,
		"unknown reason": `INSERT INTO earn_eligibility (user_id, can_earn, reason, version, event_id, updated_at) VALUES ($1, false, 'admin', 1, 'e', now())`,
	} {
		if _, err := pool.Exec(context.Background(), q, user(t)); pgCode(err) != "23514" { // check_violation
			t.Errorf("%s: err = %v, want check_violation", name, err)
		}
	}
}

// TestConcurrentEarningEventsKeepHighestVersion: versions 1–20 of one user at once leave the
// highest (even versions can earn), whatever order they commit in.
func TestConcurrentEarningEventsKeepHighestVersion(t *testing.T) {
	requireDB(t)
	u := user(t)
	svc := service(t0)
	var wg sync.WaitGroup
	errs := make(chan error, 20)
	for v := int64(1); v <= 20; v++ {
		canEarn, reason := v%2 == 0, "sponsor_member"
		if canEarn {
			reason = "none"
		}
		wg.Go(func() {
			eventID := fmt.Sprintf("%s:v%d", u, v)
			data := fmt.Sprintf(`{"user_id":%q,"can_earn":%t,"reason":%q,"version":%d}`, u, canEarn, reason, v)
			raw := fmt.Sprintf(`{"event_id":%q,"type":%q,"occurred_at":%q,"data":%s}`, eventID, ledger.EventUserEarningChanged, t0.Format(time.RFC3339), data)
			_, err := svc.HandleEvent(context.Background(),
				ledger.Event{EventID: eventID, Type: ledger.EventUserEarningChanged, OccurredAt: t0, Data: []byte(data)}, []byte(raw))
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if e, _ := eligibility(t, u); !e.canEarn || e.version != 20 || e.eventID != u+":v20" {
		t.Errorf("earn_eligibility = %+v, want can_earn at v20", e)
	}
}

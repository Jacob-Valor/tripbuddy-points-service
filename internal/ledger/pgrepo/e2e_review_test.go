package pgrepo_test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo"
)

func hashOf(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }

// reviewID is the first id with the prefix inside (or outside) the spot-check sample: review ids
// are global, so each test makes its own.
func reviewID(prefix string, sampled bool) string {
	for i := 0; ; i++ {
		id := fmt.Sprintf("%s-r%d", prefix, i)
		if earn.DefaultReview.SpotCheck(id) == sampled {
			return id
		}
	}
}

// fullReviewData is worth 40 (5 stars, text 64, 4 photos, visited); hashes unique per review id.
func fullReviewData(userID, reviewID, placeID, vendorID string) earn.ReviewCreated {
	return earn.ReviewCreated{ReviewID: reviewID, UserID: userID, PlaceID: placeID, VendorID: vendorID, PhoneVerified: true,
		Stars: 5, TextLength: 64, TextSHA256: hashOf("text " + reviewID),
		PhotoSHA256: []string{hashOf("1" + reviewID), hashOf("2" + reviewID), hashOf("3" + reviewID), hashOf("4" + reviewID)},
		VideoSHA256: []string{}, Visited: true}
}

func signedReview(eventID string, occurred time.Time, c earn.ReviewCreated) *http.Request {
	data, _ := json.Marshal(c)
	return signedBody(eventID, fmt.Sprintf(`{"event_id":%q,"type":"review.created","occurred_at":%q,"data":%s}`,
		eventID, occurred.UTC().Format(time.RFC3339), data))
}

func signedReviewDelete(userID, eventID, reviewID string, occurred time.Time) *http.Request {
	return signedBody(eventID, fmt.Sprintf(`{"event_id":%q,"type":"review.deleted","occurred_at":%q,"data":{"review_id":%q,"user_id":%q}}`,
		eventID, occurred.UTC().Format(time.RFC3339), reviewID, userID))
}

func decideReview(t *testing.T, d ledger.ReviewDecision) (ledger.ReviewDecided, error) {
	t.Helper()
	svc := service(time.Now())
	var out ledger.ReviewDecided
	err := pgx.BeginFunc(context.Background(), pool, func(tx pgx.Tx) error {
		var err error
		out, err = svc.DecideReview(context.Background(), pgrepo.WithTx(tx), d)
		return err
	})
	return out, err
}

// TestHTTPReviewSeededOff: migration 00054 seeds earn.rule.review off with its audit line, so a
// review pays nothing until a person turns the rule on.
func TestHTTPReviewSeededOff(t *testing.T) {
	requireDB(t)
	u := user(t)
	res := eventResult(t, router(pool), signedReview(u+":c1", time.Now(), fullReviewData(u, reviewID(u, false), u+"-pl", "")))
	if res.Outcome != earn.OutcomePaused || res.Amount != 0 || res.EntryID != nil {
		t.Fatalf("review.created with the seeded switch = %+v", res)
	}
	if n := countRows(t, `SELECT count(*) FROM kill_switch_changes WHERE key = $1 AND off AND actor_id = 'migration'`,
		earn.RuleSwitchKey(earn.RuleReview)); n != 1 {
		t.Errorf("seed audit rows %d", n)
	}
}

// TestHTTPReviewEarnsLockedAndTakesBack: signed review.created through the HTTP endpoint on
// Postgres pays 40 locked for 7 days (category create, Lao day of writing); a second review of the
// same place within 30 days earns nothing; review.deleted takes the 40 back once.
func TestHTTPReviewEarnsLockedAndTakesBack(t *testing.T) {
	requireDB(t)
	ruleOn(t, earn.RuleReview)
	u := user(t)
	h := router(pool)
	at := time.Now().Add(-time.Minute)
	id := reviewID(u, false)

	res := eventResult(t, h, signedReview(u+":c1", at, fullReviewData(u, id, u+"-pl", "")))
	if res.Outcome != earn.OutcomeAwarded || res.Amount != 40 || res.EntryID == nil || res.RuleKey != earn.ReviewRuleKey(id, u) {
		t.Fatalf("review.created = %+v", res)
	}
	var category, reason string
	var spendable time.Time
	if err := pool.QueryRow(context.Background(), `SELECT category, reason, spendable_after FROM point_entries WHERE id = $1`, *res.EntryID).
		Scan(&category, &reason, &spendable); err != nil {
		t.Fatal(err)
	}
	if category != earn.CategoryCreate || reason != ledger.ReasonReview || !spendable.Equal(at.Truncate(time.Second).Add(7*24*time.Hour)) {
		t.Errorf("entry: %s %s %s", category, reason, spendable)
	}
	if v := wallet(t, service(time.Now()), u); v.Balance != 40 || v.Locked != 40 {
		t.Errorf("wallet = %+v", v)
	}
	again := fullReviewData(u, id+"b", u+"-pl", "")
	if res := eventResult(t, h, signedReview(u+":c2", at, again)); res.Outcome != earn.OutcomePlaceReviewLimit || res.Amount != 0 {
		t.Errorf("same place = %+v", res)
	}
	if res := eventResult(t, h, signedReview(u+":c1", at, fullReviewData(u, id, u+"-pl", ""))); !res.Duplicate || res.Amount != 40 {
		t.Errorf("redelivery = %+v", res)
	}

	del := eventResult(t, h, signedReviewDelete(u, u+":d1", id, time.Now()))
	if del.Outcome != ledger.OutcomeTakenBack || del.Amount != -40 || del.RuleKey != earn.ReviewTakeBackRuleKey(id, u) {
		t.Fatalf("review.deleted = %+v", del)
	}
	if again := eventResult(t, h, signedReviewDelete(u, u+":d2", id, time.Now())); again.Outcome != earn.OutcomeAlreadyProcessed {
		t.Errorf("second delete = %+v", again)
	}
	if v := wallet(t, service(time.Now()), u); v.Balance != 0 || v.Locked != 0 {
		t.Errorf("wallet after delete = %+v", v)
	}
	if n := countRows(t, `SELECT count(*) FROM reviews WHERE user_id = $1 AND status = 'deleted'`, u); n != 1 {
		t.Errorf("deleted rows %d", n)
	}
	assertWalletMatchesLedger(t, u)
}

// TestHTTPReviewOwnVenueAndReel: active staff of the reviewed place's vendor earn nothing; a reel
// (post.created kind reel) earns as a post with its own reason.
func TestHTTPReviewOwnVenueAndReel(t *testing.T) {
	requireDB(t)
	ruleOn(t, earn.RuleReview)
	u := user(t)
	h := router(pool)
	if _, err := pool.Exec(context.Background(),
		`INSERT INTO vendor_staff (vendor_id, user_id, active, version, updated_at) VALUES ($1, $2, true, 1, now())`, u+"-v", u); err != nil {
		t.Fatal(err)
	}
	if res := eventResult(t, h, signedReview(u+":c1", time.Now(), fullReviewData(u, reviewID(u, false), u+"-pl", u+"-v"))); res.Outcome != earn.OutcomeOwnVenue {
		t.Errorf("own venue = %+v", res)
	}
	if res := eventResult(t, h, signedReview(u+":c2", time.Now(), fullReviewData(u, reviewID(u+"x", false), u+"-pl2", "other-v"))); res.Amount != 40 {
		t.Errorf("other venue = %+v", res)
	}
	body := fmt.Sprintf(`{"event_id":%q,"type":"post.created","occurred_at":%q,"data":{"post_id":"p1","user_id":%q,"place_tagged":true,`+
		`"new_media_count":1,"caption_length":20,"phone_verified":true,"kind":"reel"}}`, u+":p1", time.Now().UTC().Format(time.RFC3339), u)
	reel := eventResult(t, h, signedBody(u+":p1", body))
	if reel.Outcome != earn.OutcomeAwarded || reel.Amount != 10 {
		t.Fatalf("reel = %+v", reel)
	}
	if n := countRows(t, `SELECT count(*) FROM point_entries WHERE user_id = $1 AND reason = $2`, u, ledger.ReasonReel); n != 1 {
		t.Errorf("reel entries %d", n)
	}
}

// TestReviewQueueOnPostgres: a reused photo flags a review into the queue (v_review_queue too);
// approving it pays; a sampled approved review waits for the spot check and its rejection takes
// the points back, clamped, the rest written off.
func TestReviewQueueOnPostgres(t *testing.T) {
	requireDB(t)
	ruleOn(t, earn.RuleReview)
	u := user(t)
	h := router(pool)
	at := time.Now().Add(-time.Minute)
	first := fullReviewData(u, reviewID(u+"a", false), u+"-pl1", "")
	if res := eventResult(t, h, signedReview(u+":c1", at, first)); res.Amount != 40 {
		t.Fatalf("first = %+v", res)
	}
	flaggedID := reviewID(u+"b", false)
	reused := fullReviewData(u, flaggedID, u+"-pl2", "")
	reused.PhotoSHA256[0] = first.PhotoSHA256[0]
	if res := eventResult(t, h, signedReview(u+":c2", at, reused)); res.Outcome != earn.OutcomeHeldForReview || res.Amount != 0 {
		t.Fatalf("reused = %+v", res)
	}
	spotID := reviewID(u+"c", true)
	if res := eventResult(t, h, signedReview(u+":c3", at, fullReviewData(u, spotID, u+"-pl3", ""))); res.Amount != 40 {
		t.Fatalf("sampled = %+v", res)
	}
	if n := countRows(t, `SELECT count(*) FROM v_review_queue WHERE review_id = ANY($1)`, []string{flaggedID, spotID}); n != 2 {
		t.Errorf("v_review_queue rows %d", n)
	}
	svc := service(time.Now())
	r, err := svc.ReviewByID(context.Background(), flaggedID)
	if err != nil || r.Queue() != ledger.QueueFlagged || len(r.Flags) != 1 || r.Flags[0] != earn.FlagPhotoReused || r.PhotoCount != 4 {
		t.Fatalf("flagged row = %+v %v", r, err)
	}
	list, err := svc.Reviews(context.Background(), ledger.ReviewFilter{Kind: ledger.QueueSpotCheck, Limit: 200})
	if err != nil || !containsReview(list, spotID) || containsReview(list, flaggedID) {
		t.Errorf("spot-check list = %v %v", list, err)
	}

	out, err := decideReview(t, ledger.ReviewDecision{ReviewID: flaggedID, Approve: true, Actor: "staff-1", Reason: "same photo, same trip"})
	if err != nil || out.Outcome != earn.OutcomeAwarded || out.Amount != 40 || out.After.Status != ledger.ReviewApproved {
		t.Fatalf("approve = %+v %v", out, err)
	}
	if _, err := decideReview(t, ledger.ReviewDecision{ReviewID: flaggedID, Actor: "staff-1", Reason: "changed my mind"}); err == nil {
		t.Error("second decision allowed")
	}
	postEntry(t, service(time.Now()), ledger.NewEntry{UserID: u, Type: ledger.TypeAdmin, Category: ledger.CategoryAdmin, Amount: -110,
		RuleKey: u + ":adj:1", FundedBy: ledger.FundedTripbuddy, Reason: "Correction", SourceType: ledger.SourceAdjustment, SourceID: "a1"})
	out, err = decideReview(t, ledger.ReviewDecision{ReviewID: spotID, Actor: "staff-1", Reason: "text copied from a blog"})
	if err != nil || out.Outcome != ledger.OutcomeTakenBack || out.Amount != -10 || out.WrittenOff != 30 {
		t.Fatalf("reject spot check = %+v %v", out, err)
	}
	if n := countRows(t, `SELECT count(*) FROM v_review_queue WHERE review_id = ANY($1)`, []string{flaggedID, spotID}); n != 0 {
		t.Errorf("still queued %d", n)
	}
	if v := wallet(t, service(time.Now()), u); v.Balance != 0 {
		t.Errorf("wallet = %+v", v)
	}
	assertWalletMatchesLedger(t, u)
}

func containsReview(list []ledger.Review, id string) bool {
	for _, r := range list {
		if r.ReviewID == id {
			return true
		}
	}
	return false
}

// TestReviewQueueSortedByDueOnPostgres: ReviewQueue orders by the due time (flagged: queued_at +
// 48 h, spot-check: written_at + 5 days), not by queued_at, and Reviews marks the overdue ones. The
// rows are dated 2001 so other tests' queue items, all due later, never come first.
func TestReviewQueueSortedByDueOnPostgres(t *testing.T) {
	requireDB(t)
	u := user(t)
	now := time.Date(2001, 3, 10, 12, 0, 0, 0, time.UTC)
	insert := func(id, status string, spot bool, written, queued time.Time) {
		t.Helper()
		outcome := earn.OutcomeHeldForReview
		if status != ledger.ReviewFlagged {
			outcome = earn.OutcomeAwarded
		}
		if _, err := pool.Exec(context.Background(), `INSERT INTO reviews (review_id, user_id, place_id, written_at, action_day, stars,
			text_length, photo_count, video_count, visited, qualified, points, outcome, status, spot_check, queued_at, event_id)
			VALUES ($1, $2, 'pl-'||$1, $3::timestamptz, ($3::timestamptz AT TIME ZONE 'UTC')::date, 5, 0, 0, 0, false, true, 5, $4, $5, $6, $7, 'ev-'||$1)`,
			id, u, written, outcome, status, spot, queued); err != nil {
			t.Fatal(err)
		}
	}
	// Queued order is flagged-new, spot-soon, flagged-old, spot-late; due order is the reverse pairs.
	insert(u+"-flagged-new", ledger.ReviewFlagged, false, now.Add(-time.Hour), now.Add(-time.Hour))                   // due now+47 h
	insert(u+"-spot-soon", ledger.ReviewApproved, true, now.Add(-119*time.Hour), now.Add(-2*time.Hour))               // due now+1 h
	insert(u+"-flagged-old", ledger.ReviewFlagged, false, now.Add(-50*time.Hour), now.Add(-50*time.Hour))             // due now-2 h
	insert(u+"-spot-late", ledger.ReviewApproved, true, now.Add(-6*24*time.Hour), now.Add(-6*24*time.Hour+time.Hour)) // due now-1 day
	list, err := service(now).Reviews(context.Background(), ledger.ReviewFilter{Limit: 4})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{u + "-spot-late", u + "-flagged-old", u + "-spot-soon", u + "-flagged-new"}
	wantOverdue := []bool{true, true, false, false}
	if len(list) != len(want) {
		t.Fatalf("list = %d items", len(list))
	}
	for i, r := range list {
		if r.ReviewID != want[i] || r.Overdue != wantOverdue[i] || r.DueAt == nil {
			t.Errorf("item %d = %s overdue %v due %v, want %s overdue %v", i, r.ReviewID, r.Overdue, r.DueAt, want[i], wantOverdue[i])
		}
	}
	if n := countRows(t, `SELECT count(*) FROM v_review_queue WHERE review_id LIKE $1 AND written_at < $2`, u+"-%", now.Add(-5*24*time.Hour)); n != 1 {
		t.Errorf("v_review_queue written_at: %d rows written over 5 days ago, want 1", n)
	}
}

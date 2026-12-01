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
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/testpg"
)

// appPool connects as the runtime role points_app (db/roles.sql applied), as cmd/api does.
func appPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	applyRoles(t)
	cfg, err := pgutil.API(4).Config(testpg.WithUser(adminDSN, "points_app", "points_app"))
	if err != nil {
		t.Fatal(err)
	}
	app, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	return app
}

func signedUserEvent(eventID, typ, userID string, version int64, occurred time.Time) *http.Request {
	return signedBody(eventID, fmt.Sprintf(`{"event_id":%q,"type":%q,"occurred_at":%q,"data":{"user_id":%q,"version":%d}}`,
		eventID, typ, occurred.UTC().Format(time.RFC3339), userID, version))
}

type userStatusRow struct {
	banned  bool
	version int64
	eventID string
}

func userStatus(t *testing.T, userID string) (userStatusRow, bool) {
	t.Helper()
	var s userStatusRow
	err := pool.QueryRow(context.Background(), `SELECT banned, version, event_id FROM user_status WHERE user_id = $1`, userID).
		Scan(&s.banned, &s.version, &s.eventID)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, false
	}
	if err != nil {
		t.Fatal(err)
	}
	return s, true
}

// TestHTTPUserBanFreezesEarn: signed user.banned / user.unbanned through the real router, as
// points_app. Ban → post refused (user_banned, decided, no entry); replay and reuse of the ban's
// event_id; an older or equal unban is stale; a newer unban lets later posts earn; the refused post
// is never paid; no ledger entry (so no feed item) comes from the user events.
func TestHTTPUserBanFreezesEarn(t *testing.T) {
	requireDB(t)
	h := router(appPool(t))
	u := user(t)
	at := time.Now().Add(-time.Minute)

	ban := signedUserEvent(u+":ban", ledger.EventUserBanned, u, 5, at)
	if res := eventResult(t, h, ban); res.Outcome != ledger.OutcomeApplied || res.Amount != 0 || res.Duplicate {
		t.Fatalf("ban = %+v", res)
	}
	if res := eventResult(t, h, signedUserEvent(u+":ban", ledger.EventUserBanned, u, 5, at)); !res.Duplicate || res.Outcome != ledger.OutcomeApplied {
		t.Errorf("ban replay = %+v", res)
	}
	w, env := do(t, h, signedUserEvent(u+":ban", ledger.EventUserBanned, u, 9, at))
	if w.Code != http.StatusUnprocessableEntity || env.Error.Code != "VALIDATION_ERROR" || env.Error.Message != "event_id reused with a different payload" {
		t.Errorf("reused event_id: %d %s", w.Code, w.Body)
	}
	if s, ok := userStatus(t, u); !ok || !s.banned || s.version != 5 || s.eventID != u+":ban" {
		t.Fatalf("user_status = %+v (%v)", s, ok)
	}

	res := eventResult(t, h, signedPost(u, u+":e1", "p1", at))
	if res.Outcome != earn.OutcomeUserBanned || res.Amount != 0 || res.EntryID != nil {
		t.Fatalf("banned post = %+v", res)
	}
	var qualified bool
	var outcome string
	if err := pool.QueryRow(context.Background(),
		`SELECT qualified, outcome FROM post_decisions WHERE user_id = $1 AND post_id = 'p1'`, u).Scan(&qualified, &outcome); err != nil {
		t.Fatal(err)
	}
	if qualified || outcome != earn.OutcomeUserBanned {
		t.Errorf("post_decisions = qualified %v outcome %s", qualified, outcome)
	}

	for _, v := range []int64{4, 5} {
		res := eventResult(t, h, signedUserEvent(fmt.Sprintf("%s:unban%d", u, v), ledger.EventUserUnbanned, u, v, at))
		if res.Outcome != ledger.OutcomeStaleVersion {
			t.Errorf("unban v%d after ban v5 = %+v, want stale_version", v, res)
		}
	}
	if s, _ := userStatus(t, u); !s.banned || s.version != 5 {
		t.Fatalf("user_status after stale unbans = %+v", s)
	}
	if res := eventResult(t, h, signedPost(u, u+":e2", "p2", at)); res.Outcome != earn.OutcomeUserBanned {
		t.Errorf("post after stale unban = %+v", res)
	}

	if res := eventResult(t, h, signedUserEvent(u+":unban6", ledger.EventUserUnbanned, u, 6, at)); res.Outcome != ledger.OutcomeApplied {
		t.Fatalf("unban v6 = %+v", res)
	}
	if s, _ := userStatus(t, u); s.banned || s.version != 6 || s.eventID != u+":unban6" {
		t.Fatalf("user_status after unban = %+v", s)
	}
	if n := entries(t, u); n != 0 {
		t.Fatalf("entries before any earn = %d, want 0", n)
	}
	if res := eventResult(t, h, signedPost(u, u+":e3", "p1", at)); res.Outcome != earn.OutcomeAlreadyProcessed || res.Amount != 0 {
		t.Errorf("refused post re-sent after unban = %+v, want already_processed", res)
	}
	if res := eventResult(t, h, signedPost(u, u+":e4", "p3", at)); res.Outcome != earn.OutcomeAwarded || res.Amount != 10 {
		t.Errorf("post after unban = %+v", res)
	}
	if n := entries(t, u); n != 1 {
		t.Errorf("entries = %d, want 1 (the post after the unban)", n)
	}
}

// TestHTTPUnbanUnknownUser: an unban for a user never banned stores banned=false at its version, so
// a late, older ban is stale.
func TestHTTPUnbanUnknownUser(t *testing.T) {
	requireDB(t)
	h := router(appPool(t))
	u := user(t)
	at := time.Now().Add(-time.Minute)

	if res := eventResult(t, h, signedUserEvent(u+":unban", ledger.EventUserUnbanned, u, 3, at)); res.Outcome != ledger.OutcomeApplied {
		t.Fatalf("unban = %+v", res)
	}
	if s, ok := userStatus(t, u); !ok || s.banned || s.version != 3 || s.eventID != u+":unban" {
		t.Fatalf("user_status = %+v (%v)", s, ok)
	}
	if res := eventResult(t, h, signedUserEvent(u+":ban", ledger.EventUserBanned, u, 2, at)); res.Outcome != ledger.OutcomeStaleVersion {
		t.Errorf("late ban = %+v", res)
	}
	if res := eventResult(t, h, signedPost(u, u+":e1", "p1", at)); res.Outcome != earn.OutcomeAwarded {
		t.Errorf("post = %+v", res)
	}
}

// TestUserStatusVersionCheck: the column refuses a version below 1 even if the service let one through.
func TestUserStatusVersionCheck(t *testing.T) {
	requireDB(t)
	_, err := pool.Exec(context.Background(),
		`INSERT INTO user_status (user_id, banned, version, event_id, updated_at) VALUES ($1, true, 0, 'e', now())`, user(t))
	if pgCode(err) != "23514" { // check_violation
		t.Errorf("version 0: err = %v, want check_violation", err)
	}
}

// TestConcurrentUserEventsKeepHighestVersion: versions 1–20 of one user, delivered at once in any
// order, leave the highest one (an unban: even versions unban), whatever order they commit in.
func TestConcurrentUserEventsKeepHighestVersion(t *testing.T) {
	requireDB(t)
	u := user(t)
	svc := service(t0)
	var wg sync.WaitGroup
	errs := make(chan error, 20)
	for v := int64(1); v <= 20; v++ {
		typ := ledger.EventUserBanned
		if v%2 == 0 {
			typ = ledger.EventUserUnbanned
		}
		wg.Go(func() {
			eventID := fmt.Sprintf("%s:v%d", u, v)
			data := fmt.Sprintf(`{"user_id":%q,"version":%d}`, u, v)
			raw := fmt.Sprintf(`{"event_id":%q,"type":%q,"occurred_at":%q,"data":%s}`, eventID, typ, t0.Format(time.RFC3339), data)
			_, err := svc.HandleEvent(context.Background(),
				ledger.Event{EventID: eventID, Type: typ, OccurredAt: t0, Data: []byte(data)}, []byte(raw))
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
	if s, _ := userStatus(t, u); s.banned || s.version != 20 || s.eventID != u+":v20" {
		t.Errorf("user_status = %+v, want unbanned at v20", s)
	}
}

package pgrepo_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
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

func signedBan(eventID, userID string, version int64, fields string, occurred time.Time) *http.Request {
	return signedBody(eventID, fmt.Sprintf(`{"event_id":%q,"type":%q,"occurred_at":%q,"data":{"user_id":%q,"version":%d%s}}`,
		eventID, ledger.EventUserBanned, occurred.UTC().Format(time.RFC3339), userID, version, fields))
}

// payoutHolds lists u's creator payout holds as "kind event ends due outcome by", oldest first.
func payoutHolds(t *testing.T, u string) []string {
	t.Helper()
	rows, err := pool.Query(context.Background(), `SELECT kind || ' ' || event_id
		|| ' ends=' || coalesce(to_char(ends_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS'), '-')
		|| ' due=' || coalesce(to_char(review_due_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS'), '-')
		|| ' ' || coalesce(outcome, 'open') || ' ' || coalesce(released_by, '-')
		FROM creator_payout_holds WHERE user_id = $1 ORDER BY placed_at, id`, u)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// TestHTTPBanHoldsFollowUserEvents: signed user.banned / user.unbanned through cmd/api's router, as
// points_app, keep one ban hold per creator (intent 0043 req. 13): a ban opens it, a newer ban moves
// it, an older ban changes nothing, the unban releases it and a late older ban never reopens it. A
// user with no creator cash gets no hold.
func TestHTTPBanHoldsFollowUserEvents(t *testing.T) {
	requireDB(t)
	h := router(appPool(t))
	u, plain := user(t), user(t)
	at := time.Now().Add(-time.Minute).UTC().Truncate(time.Second)
	if _, err := pool.Exec(context.Background(), `INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, reason, created_by, created_at)
		VALUES ($1, 'migration', 50000, 'migration:' || $1, 'old wallet cash', 'system', now())`, u); err != nil {
		t.Fatal(err)
	}
	stamp := func(v time.Time) string { return v.UTC().Format("2006-01-02T15:04:05") }
	due := "due=" + stamp(at.AddDate(0, 0, e2eBanHoldDays))
	until := at.Add(30 * 24 * time.Hour)
	steps := []struct {
		name    string
		req     *http.Request
		outcome string
		holds   []string
	}{
		{"ban, no kind", signedBan(u+":b2", u, 2, "", at), ledger.OutcomeApplied,
			[]string{"ban_unknown " + u + ":b2 ends=- " + due + " open -"}},
		{"older timed ban", signedBan(u+":b1", u, 1, fmt.Sprintf(`,"kind":"timed","until":%q`, until.Format(time.RFC3339)), at), ledger.OutcomeStaleVersion,
			[]string{"ban_unknown " + u + ":b2 ends=- " + due + " open -"}},
		{"newer timed ban", signedBan(u+":b3", u, 3, fmt.Sprintf(`,"kind":"timed","until":%q`, until.Format(time.RFC3339)), at), ledger.OutcomeApplied,
			[]string{"ban_timed " + u + ":b3 ends=" + stamp(until) + " due=- open -"}},
		{"newer cheating ban", signedBan(u+":b4", u, 4, `,"kind":"cheating","until":null`, at), ledger.OutcomeApplied,
			[]string{"ban_cheating " + u + ":b4 ends=- " + due + " open -"}},
		{"unban", signedUserEvent(u+":n5", ledger.EventUserUnbanned, u, 5, at), ledger.OutcomeApplied,
			[]string{"ban_cheating " + u + ":b4 ends=- " + due + " released system"}},
		{"late older ban", signedBan(u+":b4late", u, 4, "", at), ledger.OutcomeStaleVersion,
			[]string{"ban_cheating " + u + ":b4 ends=- " + due + " released system"}},
		{"ban again", signedBan(u+":b6", u, 6, "", at), ledger.OutcomeApplied,
			[]string{"ban_cheating " + u + ":b4 ends=- " + due + " released system", "ban_unknown " + u + ":b6 ends=- " + due + " open -"}},
	}
	for _, s := range steps {
		if res := eventResult(t, h, s.req); res.Outcome != s.outcome {
			t.Fatalf("%s = %+v, want %s", s.name, res, s.outcome)
		}
		if got := payoutHolds(t, u); !slices.Equal(got, s.holds) {
			t.Fatalf("%s: holds\n%q\nwant\n%q", s.name, got, s.holds)
		}
	}
	if res := eventResult(t, h, signedBan(plain+":b1", plain, 1, `,"kind":"cheating"`, at)); res.Outcome != ledger.OutcomeApplied {
		t.Fatalf("ban without creator cash = %+v", res)
	}
	if got := payoutHolds(t, plain); len(got) != 0 {
		t.Errorf("hold for a user with no creator cash: %q", got)
	}
}

// TestHTTPUnknownBanKindStillBans: a user.banned whose kind points does not know, or whose kind is
// null, is answered 200 and bans the user, and a creator's cash is held as ban_unknown with a review
// date (spec req. 15, owner 2026-12-10). until on a kind other than timed is ignored.
func TestHTTPUnknownBanKindStillBans(t *testing.T) {
	requireDB(t)
	h := router(appPool(t))
	u := user(t)
	at := time.Now().Add(-time.Minute).UTC().Truncate(time.Second)
	if _, err := pool.Exec(context.Background(), `INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, reason, created_by, created_at)
		VALUES ($1, 'migration', 50000, 'migration:' || $1, 'old wallet cash', 'system', now())`, u); err != nil {
		t.Fatal(err)
	}
	due := "due=" + at.AddDate(0, 0, e2eBanHoldDays).Format("2006-01-02T15:04:05")
	until := at.Add(30 * 24 * time.Hour).Format(time.RFC3339)
	w, _ := do(t, h, signedBan(u+":b1", u, 1, fmt.Sprintf(`,"kind":"suspended","until":%q`, until), at))
	if w.Code != http.StatusOK {
		t.Fatalf("kind suspended = %d %s, want 200", w.Code, w.Body)
	}
	if s, ok := userStatus(t, u); !ok || !s.banned || s.version != 1 {
		t.Fatalf("user_status = %+v (%v), want banned at v1", s, ok)
	}
	if got, want := payoutHolds(t, u), []string{"ban_unknown " + u + ":b1 ends=- " + due + " open -"}; !slices.Equal(got, want) {
		t.Fatalf("holds\n%q\nwant\n%q", got, want)
	}
	if res := eventResult(t, h, signedPost(u, u+":e1", "p1", at)); res.Outcome != earn.OutcomeUserBanned {
		t.Errorf("post while banned = %+v, want user_banned", res)
	}

	if res := eventResult(t, h, signedBan(u+":b2", u, 2, `,"kind":null,"until":null`, at)); res.Outcome != ledger.OutcomeApplied {
		t.Fatalf("kind null = %+v", res)
	}
	if got, want := payoutHolds(t, u), []string{"ban_unknown " + u + ":b2 ends=- " + due + " open -"}; !slices.Equal(got, want) {
		t.Errorf("holds after kind null\n%q\nwant\n%q", got, want)
	}
}

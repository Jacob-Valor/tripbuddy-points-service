package pgrepo_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/testpg"
)

// Account lifecycle through the real router as points_app (intents 0052-0054).

func signedAgeEvent(eventID, userID, t13, t18 string, version int64, occurred time.Time) *http.Request {
	q := func(s string) string {
		if s == "" {
			return "null"
		}
		return fmt.Sprintf("%q", s)
	}
	return signedBody(eventID, fmt.Sprintf(`{"event_id":%q,"type":%q,"occurred_at":%q,"data":{"user_id":%q,"turns_13_on":%s,"turns_18_on":%s,"version":%d}}`,
		eventID, ledger.EventUserAgeChanged, occurred.UTC().Format(time.RFC3339), userID, q(t13), q(t18), version))
}

func decision(t *testing.T, userID, postID string) (bool, string) {
	t.Helper()
	var qualified bool
	var outcome string
	if err := pool.QueryRow(context.Background(), `SELECT qualified, outcome FROM post_decisions WHERE user_id = $1 AND post_id = $2`, userID, postID).
		Scan(&qualified, &outcome); err != nil {
		t.Fatal(err)
	}
	return qualified, outcome
}

// TestHTTPAgeRefusesEarn: a user who turns 13 tomorrow (Lao date) is refused (under_age, decided);
// a stale age event changes nothing; a newer one with today's date lets the next post earn; null
// dates are stored as unknown, which this router (earn.Default) allows.
func TestHTTPAgeRefusesEarn(t *testing.T) {
	requireDB(t)
	h := router(appPool(t))
	u := user(t)
	at := time.Now().Add(-time.Minute)
	today := earn.LaoDay(at)
	tomorrow := today.AddDate(0, 0, 1).Format(time.DateOnly)

	if res := eventResult(t, h, signedAgeEvent(u+":a1", u, tomorrow, today.AddDate(5, 0, 1).Format(time.DateOnly), 3, at)); res.Outcome != ledger.OutcomeApplied {
		t.Fatalf("age = %+v", res)
	}
	var t13, t18 time.Time
	if err := pool.QueryRow(context.Background(), `SELECT turns_13_on, turns_18_on FROM user_ages WHERE user_id = $1`, u).Scan(&t13, &t18); err != nil ||
		t13.Format(time.DateOnly) != tomorrow {
		t.Fatalf("user_ages %v %v %v", t13, t18, err)
	}
	if res := eventResult(t, h, signedPost(u, u+":e1", "p1", at)); res.Outcome != earn.OutcomeUnderAge || res.Amount != 0 || res.EntryID != nil {
		t.Fatalf("post = %+v", res)
	}
	if q, o := decision(t, u, "p1"); q || o != earn.OutcomeUnderAge {
		t.Errorf("post_decisions %v %s", q, o)
	}
	if res := eventResult(t, h, signedAgeEvent(u+":a0", u, "2000-01-01", "2005-01-01", 3, at)); res.Outcome != ledger.OutcomeStaleVersion {
		t.Errorf("equal version = %+v", res)
	}
	eventResult(t, h, signedAgeEvent(u+":a2", u, today.Format(time.DateOnly), today.AddDate(5, 0, 0).Format(time.DateOnly), 4, at))
	if res := eventResult(t, h, signedPost(u, u+":e2", "p2", at)); res.Outcome != earn.OutcomeAwarded {
		t.Errorf("post on the 13th birthday = %+v", res)
	}
	if res := eventResult(t, h, signedAgeEvent(u+":a3", u, "", "", 5, at)); res.Outcome != ledger.OutcomeApplied {
		t.Errorf("unknown = %+v", res)
	}
	var known bool
	if err := pool.QueryRow(context.Background(), `SELECT turns_13_on IS NOT NULL FROM user_ages WHERE user_id = $1`, u).Scan(&known); err != nil || known {
		t.Errorf("null dates stored as %v (%v)", known, err)
	}
	if n := entries(t, u); n != 1 {
		t.Errorf("entries = %d, want 1", n)
	}
}

// TestHTTPAgeUnknownRefused: with EARN_AGE_UNKNOWN=refuse (the Spec §3.3 rule) a user with no age row
// is refused age_unknown.
func TestHTTPAgeUnknownRefused(t *testing.T) {
	requireDB(t)
	app := appPool(t)
	s := earn.Default
	s.RefuseUnknownAge = true
	svc := ledger.NewService(pgrepo.New(app), switches(app), s, nil)
	u := user(t)
	ev, raw := postEvent(u, post{eventID: "e1", postID: "p1", at: time.Now().Add(-time.Minute)})
	res, err := svc.HandleEvent(context.Background(), ev, raw)
	if err != nil || res.Outcome != earn.OutcomeAgeUnknown {
		t.Errorf("post = %+v, %v", res, err)
	}
}

// TestHTTPDeletionPendingRefusesEarn: user.deletion_requested stores the request time (occurred_at)
// and refuses earning; an older cancel is stale; a newer one lets the next post earn.
func TestHTTPDeletionPendingRefusesEarn(t *testing.T) {
	requireDB(t)
	h := router(appPool(t))
	u := user(t)
	at := time.Now().Add(-time.Hour).Truncate(time.Second)
	if res := eventResult(t, h, signedUserEvent(u+":d", ledger.EventUserDeletionRequested, u, 5, at)); res.Outcome != ledger.OutcomeApplied {
		t.Fatalf("requested = %+v", res)
	}
	var pending bool
	var requested time.Time
	if err := pool.QueryRow(context.Background(), `SELECT pending, requested_at FROM account_deletions WHERE user_id = $1`, u).Scan(&pending, &requested); err != nil ||
		!pending || !requested.Equal(at) {
		t.Fatalf("account_deletions %v %v %v", pending, requested, err)
	}
	if res := eventResult(t, h, signedPost(u, u+":e1", "p1", at)); res.Outcome != earn.OutcomeDeletionPending {
		t.Errorf("post = %+v", res)
	}
	if res := eventResult(t, h, signedUserEvent(u+":c0", ledger.EventUserDeletionCancelled, u, 4, at)); res.Outcome != ledger.OutcomeStaleVersion {
		t.Errorf("older cancel = %+v", res)
	}
	if res := eventResult(t, h, signedUserEvent(u+":c1", ledger.EventUserDeletionCancelled, u, 6, at)); res.Outcome != ledger.OutcomeApplied {
		t.Errorf("cancel = %+v", res)
	}
	if res := eventResult(t, h, signedPost(u, u+":e2", "p2", at)); res.Outcome != earn.OutcomeAwarded {
		t.Errorf("post after cancel = %+v", res)
	}
}

func adminPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	applyRoles(t)
	if _, err := pool.Exec(context.Background(), `ALTER ROLE points_admin PASSWORD 'points_admin'`); err != nil {
		t.Fatal(err)
	}
	cfg, err := pgutil.API(2).Config(testpg.WithUser(adminDSN, "points_admin", "points_admin"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

// TestHTTPTestGroup: staff start a run as points_admin; new users posting through the router are
// assigned once by bucket (test users refused test_group, control users paid); a user with
// earlier points is not assigned; the staff state counts both groups; a second start conflicts;
// ending releases the test users at once. The run is ended on cleanup: the database is shared.
func TestHTTPTestGroup(t *testing.T) {
	requireDB(t)
	h := router(appPool(t))
	groups := ledger.NewTestGroups(pgrepo.New(adminPool(t)), earn.Default.TestGroup)
	ctx := context.Background()
	at := time.Now().Add(-time.Minute)

	old := user(t)
	if res := eventResult(t, h, signedPost(old, old+":e0", "p0", at)); res.Outcome != earn.OutcomeAwarded {
		t.Fatalf("before the test = %+v", res)
	}
	if _, err := groups.Change(ctx, ledger.TestGroupChange{Running: true, Split: earn.SplitStandard, Reason: "1a launch test", ActorID: "staff-a"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = groups.Change(ctx, ledger.TestGroupChange{Reason: "test cleanup", ActorID: "staff-a"})
	})
	_, err := groups.Change(ctx, ledger.TestGroupChange{Running: true, Split: earn.SplitSmall, Reason: "second start", ActorID: "staff-b"})
	if be, ok := apperr.As(err); !ok || be.Code != "TEST_GROUP_RUNNING" {
		t.Errorf("second start: %v", err)
	}

	var testers []string
	inTest, inCtl := 0, 0
	for i := range 16 {
		u := user(t)
		res := eventResult(t, h, signedPost(u, u+":e1", "p1", at))
		var member bool
		if err := pool.QueryRow(ctx, `SELECT in_test FROM test_group_members WHERE user_id = $1`, u).Scan(&member); err != nil {
			t.Fatalf("user %d not assigned: %v", i, err)
		}
		if member != earn.InTestGroup(earn.TestGroupBucket(u), 5000) {
			t.Errorf("%s: in_test %v, bucket %d", u, member, earn.TestGroupBucket(u))
		}
		want := earn.OutcomeAwarded
		if member {
			want = earn.OutcomeTestGroup
			testers = append(testers, u)
			inTest++
		} else {
			inCtl++
		}
		if res.Outcome != want {
			t.Errorf("%s (in test %v) = %+v", u, member, res)
		}
	}
	if len(testers) == 0 || inCtl == 0 {
		t.Fatalf("split %d / %d", inTest, inCtl)
	}
	if res := eventResult(t, h, signedPost(old, old+":e1", "p1", at)); res.Outcome != earn.OutcomeAwarded {
		t.Errorf("existing user = %+v", res)
	}
	if n := countRows(t, `SELECT count(*) FROM test_group_members WHERE user_id = $1`, old); n != 0 {
		t.Error("existing user assigned")
	}
	v, err := groups.State(ctx)
	if err != nil || !v.Running || v.InTest != inTest || v.InControl != inCtl || v.SplitBP != 5000 || *v.Split != earn.SplitStandard {
		t.Errorf("state %+v, %v", v, err)
	}

	if _, err := groups.Change(ctx, ledger.TestGroupChange{Reason: "day 90 decision", ActorID: "staff-a"}); err != nil {
		t.Fatal(err)
	}
	if res := eventResult(t, h, signedPost(testers[0], testers[0]+":e2", "p2", at)); res.Outcome != earn.OutcomeAwarded {
		t.Errorf("tester after the end = %+v", res)
	}
	if v, _ := groups.State(ctx); v.Running || v.EndedAt == nil || v.InTest != inTest {
		t.Errorf("ended state %+v", v)
	}
	_, err = groups.Change(ctx, ledger.TestGroupChange{Reason: "end again", ActorID: "staff-a"})
	if be, ok := apperr.As(err); !ok || be.Code != "TEST_GROUP_NOT_RUNNING" {
		t.Errorf("second end: %v", err)
	}
}

// TestLifecycleTableChecks: the CHECKs and append-only triggers of 00057 and 00058.
func TestLifecycleTableChecks(t *testing.T) {
	requireDB(t)
	ctx := context.Background()
	// A change and a member exist, so the triggers below have rows to refuse.
	if _, err := pool.Exec(ctx, `INSERT INTO test_group_changes (running, split, reason, changed_by) VALUES (false, NULL, 'checks setup', 's')`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO test_group_members (user_id, run_id, in_test, bucket, split_bp, assigned_at)
		SELECT $1, max(id), false, 600, 500, now() FROM test_group_changes`, user(t)); err != nil {
		t.Fatal(err)
	}
	for name, q := range map[string]string{
		"age one date":          `INSERT INTO user_ages (user_id, turns_13_on, turns_18_on, version, event_id, updated_at) VALUES ($1, '2020-01-01', NULL, 1, 'e', now())`,
		"age order":             `INSERT INTO user_ages (user_id, turns_13_on, turns_18_on, version, event_id, updated_at) VALUES ($1, '2020-01-01', '2019-01-01', 1, 'e', now())`,
		"deletion no time":      `INSERT INTO account_deletions (user_id, pending, requested_at, version, event_id, updated_at) VALUES ($1, true, NULL, 1, 'e', now())`,
		"deletion version 0":    `INSERT INTO account_deletions (user_id, pending, requested_at, version, event_id, updated_at) VALUES ($1, false, NULL, 0, 'e', now())`,
		"run without split":     `INSERT INTO test_group_changes (running, split, reason, changed_by) VALUES (true, NULL, 'start ' || $1, 's')`,
		"run short reason":      `INSERT INTO test_group_changes (running, split, reason, changed_by) VALUES (false, NULL, left($1, 0) || 'ab', 's')`,
		"member split mismatch": `INSERT INTO test_group_members (user_id, run_id, in_test, bucket, split_bp, assigned_at) SELECT $1, max(id), true, 600, 500, now() FROM test_group_changes`,
	} {
		if _, err := pool.Exec(ctx, q, user(t)); pgCode(err) != "23514" {
			t.Errorf("%s: err = %v, want check_violation", name, err)
		}
	}
	if _, err := pool.Exec(ctx, `UPDATE test_group_changes SET reason = 'rewritten'`); pgCode(err) != "23001" { // restrict_violation
		t.Errorf("update test_group_changes: %v", err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM test_group_members`); pgCode(err) != "23001" {
		t.Errorf("delete test_group_members: %v", err)
	}
}

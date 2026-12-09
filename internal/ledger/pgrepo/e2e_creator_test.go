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
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/testpg"
)

const (
	noFounding = `"founding_from":null,"founding_until":null`
	metTarget  = `{"month":"2026-11","met":true,"followers":240,"followers_target":100,"views_30d":3150,"views_target":1500}`
)

func creatorBody(eventID, userID string, version int64, ready bool, founding, target string, occurred time.Time) string {
	return fmt.Sprintf(`{"event_id":%q,"type":%q,"occurred_at":%q,"data":{"user_id":%q,"version":%d,"payout_ready":%t,%s,"target":%s}}`,
		eventID, ledger.EventCreatorEligibilityChanged, occurred.UTC().Format(time.RFC3339), userID, version, ready, founding, target)
}

func signedCreator(eventID, userID string, version int64, ready bool, occurred time.Time) *http.Request {
	return signedBody(eventID, creatorBody(eventID, userID, version, ready, noFounding, metTarget, occurred))
}

type creatorRow struct {
	version      int64
	ready        bool
	readyFirstAt *time.Time
}

func creatorState(t *testing.T, userID string) (creatorRow, bool) {
	t.Helper()
	var c creatorRow
	err := pool.QueryRow(context.Background(), `SELECT version, payout_ready, payout_ready_first_at FROM creators WHERE user_id = $1`, userID).
		Scan(&c.version, &c.ready, &c.readyFirstAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, false
	}
	if err != nil {
		t.Fatal(err)
	}
	return c, true
}

func historyVersions(t *testing.T, userID string) []int64 {
	t.Helper()
	rows, err := pool.Query(context.Background(), `SELECT version FROM creator_eligibility WHERE user_id = $1 ORDER BY version`, userID)
	if err != nil {
		t.Fatal(err)
	}
	vs, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}
	return vs
}

func sameInstant(a *time.Time, b time.Time) bool { return a != nil && a.Equal(b.Truncate(time.Second)) }

// TestHTTPCreatorEligibility: signed creator.eligibility_changed through the real router, as
// points_app. Applied, replay, reused event_id, already stored version, a late lower version (kept
// as history, state unchanged), and payout_ready_first_at moving earlier, never later or cleared.
// No point entry and no wallet are written.
func TestHTTPCreatorEligibility(t *testing.T) {
	requireDB(t)
	h := router(appPool(t))
	u := user(t)
	at := time.Now().Add(-3 * time.Hour).Truncate(time.Second)

	if res := eventResult(t, h, signedCreator(u+":v5", u, 5, false, at)); res.Outcome != ledger.OutcomeApplied || res.Amount != 0 ||
		res.RuleKey != "" || res.EntryID != nil || res.ActionDay != "" || res.Duplicate {
		t.Fatalf("v5 = %+v", res)
	}
	if c, ok := creatorState(t, u); !ok || c.version != 5 || c.ready || c.readyFirstAt != nil {
		t.Fatalf("creators after v5 = %+v (%v)", c, ok)
	}
	var effective time.Time
	if err := pool.QueryRow(context.Background(), `SELECT effective_on FROM creator_eligibility WHERE user_id = $1 AND version = 5`, u).Scan(&effective); err != nil {
		t.Fatal(err)
	}
	if !effective.Equal(earn.LaoDay(at)) {
		t.Errorf("effective_on = %v, want the Lao day of %v", effective, at)
	}

	if res := eventResult(t, h, signedCreator(u+":v5", u, 5, false, at)); !res.Duplicate || res.Outcome != ledger.OutcomeApplied {
		t.Errorf("replay = %+v", res)
	}
	w, env := do(t, h, signedCreator(u+":v5", u, 9, true, at))
	if w.Code != http.StatusUnprocessableEntity || env.Error.Code != "VALIDATION_ERROR" {
		t.Errorf("reused event_id: %d %s", w.Code, w.Body)
	}
	if res := eventResult(t, h, signedCreator(u+":v5b", u, 5, true, at)); res.Outcome != ledger.OutcomeStaleVersion {
		t.Errorf("stored version again = %+v, want stale_version", res)
	}

	if res := eventResult(t, h, signedCreator(u+":v7", u, 7, true, at)); res.Outcome != ledger.OutcomeApplied {
		t.Fatalf("v7 = %+v", res)
	}
	if c, _ := creatorState(t, u); c.version != 7 || !c.ready || !sameInstant(c.readyFirstAt, at) {
		t.Fatalf("creators after v7 = %+v", c)
	}

	// Late v6, payout-ready two hours earlier: history and an earlier first time, nothing else.
	earlier := at.Add(-2 * time.Hour)
	if res := eventResult(t, h, signedCreator(u+":v6", u, 6, true, earlier)); res.Outcome != ledger.OutcomeStaleVersion {
		t.Fatalf("late v6 = %+v, want stale_version", res)
	}
	if c, _ := creatorState(t, u); c.version != 7 || !c.ready || !sameInstant(c.readyFirstAt, earlier) {
		t.Fatalf("creators after late v6 = %+v", c)
	}

	// v8 not ready: the flag follows, the first time stays.
	if res := eventResult(t, h, signedCreator(u+":v8", u, 8, false, at.Add(time.Minute))); res.Outcome != ledger.OutcomeApplied {
		t.Fatalf("v8 = %+v", res)
	}
	// Late v4, ready later than the first time: never moves it later.
	if res := eventResult(t, h, signedCreator(u+":v4", u, 4, true, at.Add(-time.Hour))); res.Outcome != ledger.OutcomeStaleVersion {
		t.Fatalf("late v4 = %+v", res)
	}
	if c, _ := creatorState(t, u); c.version != 8 || c.ready || !sameInstant(c.readyFirstAt, earlier) {
		t.Fatalf("creators after v8 and late v4 = %+v", c)
	}
	if got := historyVersions(t, u); fmt.Sprint(got) != "[4 5 6 7 8]" {
		t.Errorf("history versions = %v", got)
	}
	if n := entries(t, u); n != 0 {
		t.Errorf("point entries = %d, want 0", n)
	}
	var wallets int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM wallets WHERE user_id = $1`, u).Scan(&wallets); err != nil || wallets != 0 {
		t.Errorf("wallets = %d (%v), want 0", wallets, err)
	}
}

// TestHTTPCreatorEligibilityRejects: each bad payload is 422 VALIDATION_ERROR and stores nothing:
// no inbound event, no creators row, no history.
func TestHTTPCreatorEligibilityRejects(t *testing.T) {
	requireDB(t)
	h := router(appPool(t))
	at := time.Now().Add(-time.Hour)
	badMet := `{"month":"2026-11","met":false,"followers":240,"followers_target":100,"views_30d":3150,"views_target":1500}`
	lowFloor := `{"month":"2026-11","met":true,"followers":240,"followers_target":10,"views_30d":3150,"views_target":1500}`
	tests := map[string]func(id, u string) string{
		"met disagrees":      func(id, u string) string { return creatorBody(id, u, 1, true, noFounding, badMet, at) },
		"target below floor": func(id, u string) string { return creatorBody(id, u, 1, true, noFounding, lowFloor, at) },
		"one founding date": func(id, u string) string {
			return creatorBody(id, u, 1, true, `"founding_from":"2026-12-17","founding_until":null`, "null", at)
		},
		"until before from": func(id, u string) string {
			return creatorBody(id, u, 1, true, `"founding_from":"2026-12-17","founding_until":"2026-12-16"`, "null", at)
		},
		"before launch day": func(id, u string) string {
			return creatorBody(id, u, 1, true, `"founding_from":"2026-10-31","founding_until":"2027-10-30"`, "null", at)
		},
		"zero version": func(id, u string) string { return creatorBody(id, u, 0, true, noFounding, "null", at) },
		"too old occurred_at": func(id, u string) string {
			return creatorBody(id, u, 1, true, noFounding, "null", time.Now().Add(-8*24*time.Hour))
		},
		"future occurred_at": func(id, u string) string {
			return creatorBody(id, u, 1, true, noFounding, "null", time.Now().Add(time.Hour))
		},
		"missing payout_ready": func(id, u string) string { return missingReady(id, u, at) },
	}
	for name, body := range tests {
		t.Run(name, func(t *testing.T) {
			u := user(t)
			id := u + ":bad"
			w, env := do(t, h, signedBody(id, body(id, u)))
			if w.Code != http.StatusUnprocessableEntity || env.Error.Code != "VALIDATION_ERROR" {
				t.Fatalf("%d %s", w.Code, w.Body)
			}
			var inbound int
			if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM inbound_events WHERE event_id = $1`, id).Scan(&inbound); err != nil || inbound != 0 {
				t.Errorf("inbound_events = %d (%v)", inbound, err)
			}
			if _, ok := creatorState(t, u); ok {
				t.Error("creators row written")
			}
			if got := historyVersions(t, u); len(got) != 0 {
				t.Errorf("history = %v", got)
			}
		})
	}
}

func missingReady(id, u string, at time.Time) string {
	return fmt.Sprintf(`{"event_id":%q,"type":%q,"occurred_at":%q,"data":{"user_id":%q,"version":1,%s,"target":null}}`,
		id, ledger.EventCreatorEligibilityChanged, at.UTC().Format(time.RFC3339), u, noFounding)
}

// TestConcurrentCreatorEventsKeepHighestVersion: versions of one creator delivered at once all land
// in the history and the row ends on the highest, whatever the order (the creators row lock).
func TestConcurrentCreatorEventsKeepHighestVersion(t *testing.T) {
	requireDB(t)
	h := router(appPool(t))
	u := user(t)
	at := time.Now().Add(-time.Hour).Truncate(time.Second)
	var wg sync.WaitGroup
	for v := int64(1); v <= 8; v++ {
		wg.Go(func() {
			w, _ := do(t, h, signedCreator(fmt.Sprintf("%s:v%d", u, v), u, v, v%2 == 0, at.Add(time.Duration(v)*time.Minute)))
			if w.Code != http.StatusOK {
				t.Errorf("v%d: %d %s", v, w.Code, w.Body)
			}
		})
	}
	wg.Wait()
	if c, _ := creatorState(t, u); c.version != 8 || !c.ready || !sameInstant(c.readyFirstAt, at.Add(2*time.Minute)) {
		t.Errorf("creators = %+v", c)
	}
	if got := historyVersions(t, u); len(got) != 8 {
		t.Errorf("history = %v", got)
	}
}

// TestCreatorEligibilityAppendOnly: the history refuses UPDATE, DELETE and TRUNCATE (trigger), even
// for the owner.
func TestCreatorEligibilityAppendOnly(t *testing.T) {
	requireDB(t)
	h := router(appPool(t))
	u := user(t)
	eventResult(t, h, signedCreator(u+":v1", u, 1, true, time.Now().Add(-time.Hour)))
	for _, stmt := range []string{
		`UPDATE creator_eligibility SET payout_ready = false WHERE user_id = $1`,
		`DELETE FROM creator_eligibility WHERE user_id = $1`,
	} {
		if _, err := pool.Exec(context.Background(), stmt, u); pgCode(err) != "23001" { // restrict_violation
			t.Errorf("%s: err = %v", stmt, err)
		}
	}
	if _, err := pool.Exec(context.Background(), `TRUNCATE creator_eligibility CASCADE`); pgCode(err) != "23001" {
		t.Errorf("TRUNCATE: err = %v", err)
	}
}

// TestCreatorRowGrants: points_admin can add a missing row and lock it, but cannot make a creator
// payout-ready (no UPDATE on version or payout_ready, its INSERT leaves the defaults); neither role
// can rewrite the history.
func TestCreatorRowGrants(t *testing.T) {
	requireDB(t)
	applyRoles(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `ALTER ROLE points_admin PASSWORD 'points_admin'`); err != nil {
		t.Fatal(err)
	}
	admin, err := pgxpool.New(ctx, testpg.WithUser(adminDSN, "points_admin", "points_admin"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	app := appPool(t)
	u := user(t)
	if _, err := admin.Exec(ctx, `INSERT INTO creators (user_id, updated_at) VALUES ($1, now())`, u); err != nil {
		t.Fatalf("admin insert: %v", err)
	}
	err = pgx.BeginFunc(ctx, admin, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `SELECT 1 FROM creators WHERE user_id = $1 FOR UPDATE`, u)
		return err
	})
	if err != nil {
		t.Errorf("admin lock: %v", err)
	}
	for _, stmt := range []string{
		`UPDATE creators SET payout_ready = true, payout_ready_first_at = now(), version = 1 WHERE user_id = $1`,
		`INSERT INTO creators (user_id, version, payout_ready, payout_ready_first_at, updated_at) VALUES ($1 || 'x', 1, true, now(), now())`,
		`INSERT INTO creator_eligibility (user_id, version, effective_on, occurred_at, payout_ready, event_id, received_at) VALUES ($1, 1, current_date, now(), true, $1, now())`,
	} {
		if _, err := admin.Exec(ctx, stmt, u); pgCode(err) != "42501" { // insufficient_privilege
			t.Errorf("admin %s: err = %v", stmt, err)
		}
	}
	if _, err := app.Exec(ctx, `INSERT INTO creators (user_id, version, updated_at) VALUES ($1 || 'y', 3, now())`, u); pgCode(err) != "42501" {
		t.Errorf("app insert with version: err = %v", err)
	}
	if _, err := app.Exec(ctx, `DELETE FROM creators WHERE user_id = $1`, u); pgCode(err) != "42501" {
		t.Errorf("app delete: err = %v", err)
	}
}

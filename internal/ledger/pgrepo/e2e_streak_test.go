package pgrepo_test

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/auth"
	"github.com/paperplanehq/tripbuddy-points-service/internal/auth/authtest"
	"github.com/paperplanehq/tripbuddy-points-service/internal/auth/pgnonces"
	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/killswitch"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/server/public"
)

// streakClock is the ledger's clock in the streak tests: the signatures use the real time, the
// ledger's Lao day and event window use this one, so a test walks through days.
type streakClock struct{ now time.Time }

func (c *streakClock) router() http.Handler {
	ks := switches(pool)
	return public.NewRouter(public.Deps{
		Ledger:       ledger.NewService(pgrepo.New(pool), ks, earn.Default, func() time.Time { return c.now }),
		KillSwitches: killswitch.NewService(ks, nil),
		Ping:         pool.Ping,
		Log:          slog.New(slog.DiscardHandler),
		Tokens:       auth.HS256(e2eJWTSecret),
		EventsSecret: e2eEventsSecret,
		AdminSecret:  e2eAdminSecret,
		Nonces:       pgnonces.New(pool),
	})
}

func openBody(userID, eventID string, secs int, at time.Time) string {
	return fmt.Sprintf(`{"event_id":%q,"type":"app.opened","occurred_at":%q,"data":{"user_id":%q,"foreground_seconds":%d,"phone_verified":true}}`,
		eventID, at.UTC().Format(time.RFC3339), userID, secs)
}

func userGet(t *testing.T, path, userID string) *http.Request {
	t.Helper()
	tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": userID, "type": auth.TypeAccess, "exp": time.Now().Add(time.Hour).Unix(),
	}).SignedString([]byte(e2eJWTSecret))
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r.Header.Set("Authorization", "Bearer "+tok)
	return r
}

func signedGet(target string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, target, nil)
	authtest.SignRequest(r, e2eEventsSecret, time.Now().Unix(), nil)
	return r
}

func decode[T any](t *testing.T, w *httptest.ResponseRecorder, env envelope) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(env.Data, &v); err != nil || w.Code != http.StatusOK || !env.Success {
		t.Fatalf("%d %s (%v)", w.Code, w.Body, err)
	}
	return v
}

// TestHTTPStreakWeekFreezeAndReminder: signed app.opened events through the HTTP endpoint on
// Postgres, day by day: +5 a day, a second open the same day pays nothing, Day 7 pays +20 more, a
// missed day is saved by the free freeze, the app's streak read and wallet agree, and the 8 PM
// list names the user the day they have not opened.
func TestHTTPStreakWeekFreezeAndReminder(t *testing.T) {
	requireDB(t)
	ruleOn(t, earn.RuleStreak)
	u, once := user(t), user(t)
	base := time.Date(2031, 3, 3, 3, 0, 0, 0, time.UTC) // Monday 10:00 Lao
	clock := &streakClock{now: base}
	h := clock.router()
	open := func(day int, user, eventID string) ledger.EventResult {
		clock.now = base.AddDate(0, 0, day)
		w, env := do(t, h, signedBody(eventID, openBody(user, eventID, 5, clock.now.Add(-time.Minute))))
		return decode[ledger.EventResult](t, w, env)
	}

	for d := range 7 {
		res := open(d, u, fmt.Sprintf("%s:d%d", u, d))
		want := 5
		if d == 6 {
			want = 25
		}
		if res.Outcome != earn.OutcomeAwarded || res.Amount != want || res.StreakDay != d+1 || res.Day7 != (d == 6) {
			t.Fatalf("day %d: %+v", d+1, res)
		}
		if d == 0 {
			if again := open(0, u, u+":d0-again"); again.Outcome != earn.OutcomeAlreadyProcessed || again.Amount != 0 {
				t.Fatalf("second open the same day = %+v", again)
			}
		}
	}
	// Monday 10 March missed: Tuesday's open saves it with the new week's free freeze (run 9).
	if res := open(8, u, u+":d8"); res.StreakDay != 9 || res.FreezesUsed != 1 || res.Amount != 5 {
		t.Fatalf("after the freeze = %+v", res)
	}
	open(8, once, once+":d8")

	clock.now = base.AddDate(0, 0, 8)
	w, env := do(t, h, userGet(t, "/api/v1/buddy-points/streak", u))
	if v := decode[ledger.StreakView](t, w, env); v != (ledger.StreakView{Today: "2031-03-11", StreakDays: 9, CycleDay: 2, CountedToday: true}) {
		t.Errorf("streak = %+v", v)
	}
	w, env = do(t, h, userGet(t, "/api/v1/buddy-points/wallet", u))
	if v := decode[ledger.WalletView](t, w, env); v.Balance != 60 || v.Locked != 0 || v.Spendable != 60 {
		t.Errorf("wallet = %+v", v)
	}
	var keys []string
	rows, err := pool.Query(context.Background(), `SELECT rule_key FROM point_entries WHERE user_id = $1 AND category = 'daily' ORDER BY id`, u)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var k string
		_ = rows.Scan(&k)
		keys = append(keys, k)
	}
	if len(keys) != 9 || keys[0] != "streak:2031-03-03:earn:"+u+":1" || keys[7] != "streak:2031-03-09:earn:"+u+":2" {
		t.Errorf("rule keys = %v", keys)
	}

	// The next day at 20:00 Lao neither has opened: u (a run of 9) is due, once (a run of 1) is not.
	clock.now = base.AddDate(0, 0, 9).Add(10 * time.Hour)
	found := map[string]int{}
	for after, pages := "", 0; pages < 100; pages++ {
		w, env := do(t, h, signedGet("/internal/v1/streak-reminders?after="+after+"&limit=2"))
		page := decode[ledger.ReminderPage](t, w, env)
		if page.Day != "2031-03-12" {
			t.Fatalf("page day = %s", page.Day)
		}
		for _, it := range page.Items {
			found[it.UserID] = it.StreakDays
		}
		if !page.More {
			break
		}
		after = page.NextAfter
	}
	if found[u] != 9 {
		t.Errorf("reminder for %s = %d, want 9 (all %v)", u, found[u], found)
	}
	if _, ok := found[once]; ok {
		t.Errorf("a run of 1 was reminded")
	}
	w, env = do(t, h, userGet(t, "/api/v1/buddy-points/streak", u))
	if v := decode[ledger.StreakView](t, w, env); !v.ReminderDue || v.StreakDays != 9 || v.CountedToday {
		t.Errorf("streak the next evening = %+v", v)
	}
}

// TestHTTPStreakRefusedDayBreaksRun: Monday counted, Tuesday not eligible (a refused row), Wednesday
// eligible again. The refused Tuesday has its row, so no freeze can save it: Wednesday is Day 1
// with no freeze used, not a unique violation on (user, lao_day).
func TestHTTPStreakRefusedDayBreaksRun(t *testing.T) {
	requireDB(t)
	ruleOn(t, earn.RuleStreak)
	u := user(t)
	base := time.Date(2031, 5, 5, 3, 0, 0, 0, time.UTC) // Monday 10:00 Lao
	clock := &streakClock{now: base}
	h := clock.router()
	open := func(day int) ledger.EventResult {
		clock.now = base.AddDate(0, 0, day)
		id := fmt.Sprintf("%s:d%d", u, day)
		w, env := do(t, h, signedBody(id, openBody(u, id, 5, clock.now.Add(-time.Minute))))
		return decode[ledger.EventResult](t, w, env)
	}
	earning := func(day int, can bool, version int64) {
		clock.now = base.AddDate(0, 0, day)
		w, env := do(t, h, signedEarningEvent(fmt.Sprintf("%s:e%d", u, version), u, can, "vendor_member", version, clock.now.Add(-2*time.Minute)))
		if res := decode[ledger.EventResult](t, w, env); res.Outcome != ledger.OutcomeApplied {
			t.Fatalf("earning_changed v%d = %+v", version, res)
		}
	}
	if res := open(0); res.Outcome != earn.OutcomeAwarded || res.StreakDay != 1 {
		t.Fatalf("Mon = %+v", res)
	}
	earning(1, false, 1)
	if res := open(1); res.Outcome != earn.OutcomeNotEligible {
		t.Fatalf("Tue = %+v", res)
	}
	earning(2, true, 2)
	if res := open(2); res.Outcome != earn.OutcomeAwarded || res.StreakDay != 1 || res.FreezesUsed != 0 || res.Amount != 5 {
		t.Fatalf("Wed = %+v", res)
	}
	var kinds []string
	rows, err := pool.Query(context.Background(), `SELECT kind FROM streak_days WHERE user_id = $1 ORDER BY lao_day`, u)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var k string
		_ = rows.Scan(&k)
		kinds = append(kinds, k)
	}
	if strings.Join(kinds, ",") != "counted,refused,counted" {
		t.Errorf("streak_days kinds = %v", kinds)
	}
}

// TestHTTPStreakRefusesAndRejects: a short session decides nothing, the seeded switch pauses, a bad payload is 422 and the
// reminder list checks its limit and signature.
func TestHTTPStreakRefusesAndRejects(t *testing.T) {
	requireDB(t)
	u := user(t)
	clock := &streakClock{now: time.Date(2031, 4, 7, 3, 0, 0, 0, time.UTC)}
	h := clock.router()
	w, env := do(t, h, signedBody(u+":short", openBody(u, u+":short", 2, clock.now)))
	if res := decode[ledger.EventResult](t, w, env); res.Outcome != earn.OutcomeNotCounted {
		t.Errorf("short session = %+v", res)
	}
	// 00064 seeds earn.rule.streak off: a counted open decides the day and pays nothing.
	w, env = do(t, h, signedBody(u+":seeded-off", openBody(u, u+":seeded-off", 5, clock.now)))
	if res := decode[ledger.EventResult](t, w, env); res.Outcome != earn.OutcomePaused || res.Amount != 0 {
		t.Errorf("open with the seeded switch = %+v", res)
	}
	body := strings.Replace(openBody(u, u+":bad", 5, clock.now), `"phone_verified":true`, `"phone_verified":"yes"`, 1)
	if w, env := do(t, h, signedBody(u+":bad", body)); w.Code != http.StatusUnprocessableEntity || env.Error.Code != "VALIDATION_ERROR" {
		t.Errorf("bad payload: %d %s", w.Code, w.Body)
	}
	if w, env := do(t, h, signedGet("/internal/v1/streak-reminders?limit=501")); w.Code != http.StatusUnprocessableEntity || env.Error.Code != "VALIDATION_ERROR" {
		t.Errorf("limit 501: %d %s", w.Code, w.Body)
	}
	if w, _ := do(t, h, signedGet("/internal/v1/streak-reminders?limit=x")); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("limit x: %d", w.Code)
	}
	r := httptest.NewRequest(http.MethodGet, "/internal/v1/streak-reminders", nil)
	if w, env := do(t, h, r); w.Code != http.StatusUnauthorized || env.Error.Code != "INVALID_SIGNATURE" {
		t.Errorf("unsigned: %d %s", w.Code, w.Body)
	}
	if w, _ := do(t, h, httptest.NewRequest(http.MethodGet, "/api/v1/buddy-points/streak", nil)); w.Code != http.StatusUnauthorized {
		t.Errorf("no token: %d", w.Code)
	}
}

// TestStreakDaysAreAppendOnly: the table refuses UPDATE and DELETE, and its CHECKs refuse a paid day
// without its entry and a saved day without a freeze.
func TestStreakDaysAreAppendOnly(t *testing.T) {
	requireDB(t)
	u := user(t)
	clock := &streakClock{now: time.Date(2031, 5, 5, 3, 0, 0, 0, time.UTC)}
	w, env := do(t, clock.router(), signedBody(u+":e", openBody(u, u+":e", 5, clock.now)))
	decode[ledger.EventResult](t, w, env)
	for _, q := range []string{`UPDATE streak_days SET points = 99 WHERE user_id = $1`, `DELETE FROM streak_days WHERE user_id = $1`} {
		if _, err := pool.Exec(context.Background(), q, u); err == nil || !strings.Contains(err.Error(), "append-only") {
			t.Errorf("%s: %v", q, err)
		}
	}
	for _, q := range []string{
		`INSERT INTO streak_days (user_id, version, lao_day, kind, outcome, streak_day, points, event_id) VALUES ($1, 9, '2031-05-01', 'counted', 'awarded', 1, 5, 'e')`,
		`INSERT INTO streak_days (user_id, version, lao_day, kind, outcome, streak_day, event_id) VALUES ($1, 9, '2031-05-01', 'saved', 'saved', 1, 'e')`,
		`INSERT INTO streak_days (user_id, version, lao_day, kind, outcome, streak_day, event_id) VALUES ($1, 9, '2031-05-05', 'counted', 'paused', 1, 'e')`,
	} {
		if _, err := pool.Exec(context.Background(), q, u); err == nil {
			t.Errorf("stored: %s", q)
		}
	}
}

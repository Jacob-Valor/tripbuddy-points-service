package pgrepo_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/api"
	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/killswitch"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/authn"
)

func adminCall(method, path, body, secret string) *http.Request {
	ts := time.Now().Unix()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set(api.HeaderTimestamp, strconv.FormatInt(ts, 10))
	r.Header.Set(api.HeaderSignature, authn.SignRequest(secret, ts, []byte(body)))
	return r
}

func putSwitch(t *testing.T, h http.Handler, key string, off bool) killswitch.Switch {
	t.Helper()
	body := fmt.Sprintf(`{"off":%t,"reason":"test %s","actor_id":"admin-7"}`, off, t.Name())
	w, env := do(t, h, adminCall(http.MethodPut, "/internal/v1/kill-switches/"+key, body, e2eAdminSecret))
	var sw killswitch.Switch
	if err := json.Unmarshal(env.Data, &sw); err != nil || w.Code != http.StatusOK {
		t.Fatalf("PUT %s off=%t: %d %s", key, off, w.Code, w.Body)
	}
	return sw
}

// switchOnAfter turns key back on when the test ends: switches are global to the shared database.
func switchOnAfter(t *testing.T, key string) {
	t.Cleanup(func() {
		_, err := switches(pool).Set(context.Background(),
			killswitch.Change{Key: key, Off: false, Reason: "test cleanup", ActorID: "test"})
		if err != nil {
			t.Errorf("cleanup %s: %v", key, err)
		}
	})
}

func eventResult(t *testing.T, h http.Handler, r *http.Request) ledger.EventResult {
	t.Helper()
	w, env := do(t, h, r)
	var res ledger.EventResult
	if err := json.Unmarshal(env.Data, &res); err != nil || w.Code != http.StatusOK {
		t.Fatalf("event: %d %s", w.Code, w.Body)
	}
	return res
}

func TestHTTPKillSwitchPausesEarning(t *testing.T) {
	requireDB(t)
	for _, key := range []string{killswitch.EarnRulePost, killswitch.EarnCategoryCreate} {
		t.Run(key, func(t *testing.T) {
			u := user(t)
			h := router(pool)
			at := time.Now().Add(-time.Minute)
			switchOnAfter(t, key)
			if sw := putSwitch(t, h, key, true); !sw.Off || sw.Key != key || sw.ChangedBy != "admin-7" {
				t.Fatalf("switch = %+v", sw)
			}

			res := eventResult(t, h, signedPost(u, u+":e1", "p1", at))
			if res.Outcome != earn.OutcomePaused || res.Amount != 0 || res.EntryID != nil {
				t.Fatalf("paused event = %+v", res)
			}
			if n := entries(t, u); n != 0 {
				t.Errorf("entries = %d, want 0", n)
			}
			var qualified bool
			var outcome string
			if err := pool.QueryRow(context.Background(),
				`SELECT qualified, outcome FROM post_decisions WHERE user_id = $1 AND post_id = 'p1'`, u).Scan(&qualified, &outcome); err != nil {
				t.Fatal(err)
			}
			if qualified || outcome != earn.OutcomePaused {
				t.Errorf("post_decisions = qualified %v outcome %s", qualified, outcome)
			}

			putSwitch(t, h, key, false)
			// The paused post is decided: re-sent later it still earns nothing.
			if res := eventResult(t, h, signedPost(u, u+":e2", "p1", at)); res.Outcome != earn.OutcomeAlreadyProcessed || res.Amount != 0 {
				t.Errorf("paused post re-sent = %+v", res)
			}
			if res := eventResult(t, h, signedPost(u, u+":e3", "p2", at)); res.Outcome != earn.OutcomeAwarded || res.Amount != 10 {
				t.Errorf("new post after switch on = %+v", res)
			}
			if w, _ := do(t, h, walletGet(t, u)); !strings.Contains(w.Body.String(), `"balance":10`) {
				t.Errorf("wallet = %s", w.Body)
			}
		})
	}
}

func TestHTTPKillSwitchAdmin(t *testing.T) {
	requireDB(t)
	h := router(pool)
	key := "redeem.vendor.v" + strconv.FormatInt(time.Now().UnixNano(), 36)
	ctx := context.Background()

	putSwitch(t, h, key, true)
	putSwitch(t, h, key, false)
	w, env := do(t, h, adminCall(http.MethodGet, "/internal/v1/kill-switches", "", e2eAdminSecret))
	var list []killswitch.Switch
	if err := json.Unmarshal(env.Data, &list); err != nil || w.Code != http.StatusOK {
		t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	found := false
	for _, sw := range list {
		if sw.Key == key {
			found = !sw.Off && sw.ChangedBy == "admin-7" && strings.HasPrefix(sw.Reason, "test ")
		}
	}
	if !found {
		t.Errorf("%s not listed as on: %s", key, w.Body)
	}

	rows, err := pool.Query(ctx, `SELECT off, actor_id FROM kill_switch_changes WHERE key = $1 ORDER BY id`, key)
	if err != nil {
		t.Fatal(err)
	}
	var audit []string
	for rows.Next() {
		var off bool
		var actor string
		if err := rows.Scan(&off, &actor); err != nil {
			t.Fatal(err)
		}
		audit = append(audit, fmt.Sprintf("%t/%s", off, actor))
	}
	rows.Close()
	if strings.Join(audit, ",") != "true/admin-7,false/admin-7" {
		t.Errorf("audit = %v", audit)
	}

	for name, tc := range map[string]struct {
		req    *http.Request
		status int
		code   string
		msg    string
	}{
		"bad key": {adminCall(http.MethodPut, "/internal/v1/kill-switches/earn.everything",
			`{"off":true,"reason":"abuse wave","actor_id":"a"}`, e2eAdminSecret), 422, "VALIDATION_ERROR", "unknown kill switch key"},
		"short reason": {adminCall(http.MethodPut, "/internal/v1/kill-switches/"+key,
			`{"off":true,"reason":"abcd","actor_id":"a"}`, e2eAdminSecret), 422, "VALIDATION_ERROR", "reason must be at least 5 characters"},
		"bad signature": {adminCall(http.MethodPut, "/internal/v1/kill-switches/"+key,
			`{"off":true,"reason":"abuse wave","actor_id":"a"}`, e2eEventsSecret), 401, "INVALID_SIGNATURE", "Request signature is missing or invalid"},
	} {
		t.Run(name, func(t *testing.T) {
			w, env := do(t, h, tc.req)
			if w.Code != tc.status || env.Error.Code != tc.code || env.Error.Message != tc.msg {
				t.Fatalf("got %d %s", w.Code, w.Body)
			}
		})
	}
	if n := countRows(t, `SELECT count(*) FROM kill_switch_changes WHERE key = $1`, key); n != 2 {
		t.Errorf("rejected calls wrote audit rows: %d", n)
	}
}

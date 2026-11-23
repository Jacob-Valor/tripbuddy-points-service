package api_test

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/api"
	"github.com/paperplanehq/tripbuddy-points-service/internal/killswitch"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/authn"
)

func adminRequest(method, path, body, secret string, ts time.Time) *http.Request {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set(api.HeaderTimestamp, strconv.FormatInt(ts.Unix(), 10))
	r.Header.Set(api.HeaderSignature, authn.SignRequest(secret, ts.Unix(), []byte(body)))
	return r
}

func TestListKillSwitches(t *testing.T) {
	res, body := serve(newServer(&fakeLedger{}), adminRequest(http.MethodGet, "/internal/v1/kill-switches", "", adminSecret, now))
	if res.Code != http.StatusOK || body["success"] != true {
		t.Fatalf("%d %v", res.Code, body)
	}
	list, _ := body["data"].([]any)
	if len(list) != 1 {
		t.Fatalf("data = %v", body["data"])
	}
	if got := keys(list[0].(map[string]any)); strings.Join(got, ",") != "changed_at,changed_by,key,off,reason" {
		t.Errorf("row keys = %v", got)
	}
}

func TestPutKillSwitch(t *testing.T) {
	f := &fakeLedger{}
	body := `{"off":true,"reason":"abuse wave","actor_id":"admin-1"}`
	res, env := serve(newServer(f), adminRequest(http.MethodPut, "/internal/v1/kill-switches/earn.rule.post", body, adminSecret, now))
	if res.Code != http.StatusOK || env["success"] != true {
		t.Fatalf("%d %v", res.Code, env)
	}
	want := killswitch.Change{Key: "earn.rule.post", Off: true, Reason: "abuse wave", ActorID: "admin-1"}
	if f.gotChange == nil || *f.gotChange != want {
		t.Errorf("change = %+v", f.gotChange)
	}
	data := env["data"].(map[string]any)
	if data["key"] != "earn.rule.post" || data["off"] != true || data["changed_by"] != "admin-1" {
		t.Errorf("data = %v", data)
	}
}

func TestKillSwitchRejects(t *testing.T) {
	put := func(body string) func() *http.Request {
		return func() *http.Request {
			return adminRequest(http.MethodPut, "/internal/v1/kill-switches/earn.rule.post", body, adminSecret, now)
		}
	}
	tests := []struct {
		name   string
		req    func() *http.Request
		ledger *fakeLedger
		status int
		code   string
	}{
		{"list signed with events secret", func() *http.Request {
			return adminRequest(http.MethodGet, "/internal/v1/kill-switches", "", eventsSecret, now)
		}, &fakeLedger{}, 401, "INVALID_SIGNATURE"},
		{"put signed with events secret", func() *http.Request {
			return adminRequest(http.MethodPut, "/internal/v1/kill-switches/earn.rule.post", `{"off":true,"reason":"abuse wave","actor_id":"a"}`, eventsSecret, now)
		}, &fakeLedger{}, 401, "INVALID_SIGNATURE"},
		{"stale timestamp", func() *http.Request {
			return adminRequest(http.MethodGet, "/internal/v1/kill-switches", "", adminSecret, now.Add(-time.Hour))
		}, &fakeLedger{}, 401, "INVALID_SIGNATURE"},
		{"unsigned", func() *http.Request {
			return httptest.NewRequest(http.MethodGet, "/internal/v1/kill-switches", nil)
		}, &fakeLedger{}, 401, "INVALID_SIGNATURE"},
		{"missing off", put(`{"reason":"abuse wave","actor_id":"a"}`), &fakeLedger{}, 422, "VALIDATION_ERROR"},
		{"unknown field", put(`{"off":true,"reason":"abuse wave","actor_id":"a","extra":1}`), &fakeLedger{}, 422, "VALIDATION_ERROR"},
		{"not json", put(`off=true`), &fakeLedger{}, 422, "VALIDATION_ERROR"},
		{"killswitch validation", put(`{"off":true,"reason":"abc","actor_id":"a"}`),
			&fakeLedger{switchErr: &killswitch.Error{Code: "VALIDATION_ERROR", Message: "reason must be at least 5 characters"}}, 422, "VALIDATION_ERROR"},
		{"killswitch busy", put(`{"off":true,"reason":"abuse wave","actor_id":"a"}`),
			&fakeLedger{switchErr: fmt.Errorf("%w: lock timeout", killswitch.ErrBusy)}, 503, "SERVICE_BUSY"},
		{"killswitch failure", put(`{"off":true,"reason":"abuse wave","actor_id":"a"}`), &fakeLedger{switchErr: errors.New("db down")}, 500, "INTERNAL_SERVER_ERROR"},
		{"list failure", func() *http.Request {
			return adminRequest(http.MethodGet, "/internal/v1/kill-switches", "", adminSecret, now)
		}, &fakeLedger{switchErr: errors.New("db down")}, 500, "INTERNAL_SERVER_ERROR"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res, body := serve(newServer(tc.ledger), tc.req())
			assertError(t, res, body, tc.status, tc.code)
			if tc.status == 401 && tc.ledger.gotChange != nil {
				t.Error("ledger called for an unauthenticated request")
			}
		})
	}
}

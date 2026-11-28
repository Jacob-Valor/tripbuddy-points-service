package adminapi_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/adminapi"
)

func send(h http.Handler, method, path, token, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res := httptest.NewRecorder()
	h.ServeHTTP(res, req)
	return res
}

func write(h http.Handler, token string) *httptest.ResponseRecorder {
	return send(h, http.MethodPut, "/api/v1/admin/kill-switches/earn.rule.post", token, `{"off":true,"reason":"abuse wave"}`)
}

func read(h http.Handler, token string) *httptest.ResponseRecorder {
	return send(h, http.MethodGet, "/api/v1/admin/kill-switches", token, "")
}

// wantLimited: 429 RATE_LIMIT_EXCEEDED in the envelope, the wait in Retry-After and in details.
func wantLimited(t *testing.T, res *httptest.ResponseRecorder, retryAfter int) {
	t.Helper()
	var env struct {
		Error struct {
			Code    string         `json:"code"`
			Details map[string]int `json:"details"`
		} `json:"error"`
	}
	_ = json.Unmarshal(res.Body.Bytes(), &env)
	if res.Code != http.StatusTooManyRequests || env.Error.Code != "RATE_LIMIT_EXCEEDED" ||
		res.Header().Get("Retry-After") != strconv.Itoa(retryAfter) || env.Error.Details["retry_after_seconds"] != retryAfter {
		t.Fatalf("%d %s, Retry-After %q; want 429 RATE_LIMIT_EXCEEDED, wait %d s", res.Code, res.Body, res.Header().Get("Retry-After"), retryAfter)
	}
}

func wantOK(t *testing.T, res *httptest.ResponseRecorder, what string) {
	t.Helper()
	if res.Code != http.StatusOK {
		t.Fatalf("%s: %d %s", what, res.Code, res.Body)
	}
}

// Writes: [10] per minute per staff user with a burst of [5]. The 11th write inside one minute is
// refused, another user and the same user's reads are untouched, and tokens come back with time.
func TestStaffWriteLimit(t *testing.T) {
	clock := now
	h := newRouterAt(&fake{}, adminapi.StaffAuth{StepUpMaxAge: 5 * time.Minute}, func() time.Time { return clock })

	for i := range 5 {
		wantOK(t, write(h, "full"), "burst write "+strconv.Itoa(i+1))
	}
	wantLimited(t, write(h, "full"), 6)
	wantOK(t, write(h, "approver"), "another user's write")
	wantOK(t, read(h, "full"), "read with the write budget spent")

	for i := range 5 { // one token every 6 s: writes 6 to 10 by 30 s
		clock = clock.Add(6 * time.Second)
		wantOK(t, write(h, "full"), "refilled write "+strconv.Itoa(i+6))
	}
	wantLimited(t, write(h, "full"), 6) // the 11th write, 30 s after the first

	clock = clock.Add(30 * time.Second)
	for i := range 5 {
		wantOK(t, write(h, "full"), "write after a full refill "+strconv.Itoa(i+1))
	}
	wantLimited(t, write(h, "full"), 6)
}

// Reads: [120] per minute per staff user, all at once if need be; spending them leaves writes alone.
func TestStaffReadLimit(t *testing.T) {
	clock := now
	h := newRouterAt(&fake{}, adminapi.StaffAuth{StepUpMaxAge: 5 * time.Minute}, func() time.Time { return clock })
	for i := range 120 {
		wantOK(t, read(h, "full"), "read "+strconv.Itoa(i+1))
	}
	wantLimited(t, read(h, "full"), 1)
	wantOK(t, read(h, "approver"), "another user's read")
	wantOK(t, write(h, "full"), "write with the read budget spent")

	clock = clock.Add(time.Second)
	wantOK(t, read(h, "full"), "first read after 1 s")
	wantOK(t, read(h, "full"), "second read after 1 s")
	wantLimited(t, read(h, "full"), 1)
}

// Unauthenticated calls are the ingress's to limit: here they are always 401, never 429.
func TestUnauthenticatedIsNotLimited(t *testing.T) {
	h := newRouterAt(&fake{}, adminapi.StaffAuth{StepUpMaxAge: 5 * time.Minute}, func() time.Time { return now })
	for range 200 {
		if res := write(h, "garbage"); res.Code != http.StatusUnauthorized {
			t.Fatalf("%d %s", res.Code, res.Body)
		}
	}
}

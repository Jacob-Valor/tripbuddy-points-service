package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/api"
	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/killswitch"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/authn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/authn/authntest"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
)

const (
	jwtSecret    = "jwt-test-secret"
	eventsSecret = "events-test-secret"
	adminSecret  = "admin-test-secret" //nolint:gosec // test fixture
)

var now = time.Date(2026, 11, 23, 3, 0, 0, 0, time.UTC)

// fakeLedger stands in for both api.Ledger and api.KillSwitches.
type fakeLedger struct {
	pingErr   error
	eventErr  error
	switchErr error
	gotEvent  ledger.Event
	gotUserID string
	gotChange *killswitch.Change
}

func (f *fakeLedger) HandleEvent(_ context.Context, ev ledger.Event, _ []byte) (ledger.EventResult, error) {
	f.gotEvent = ev
	if f.eventErr != nil {
		return ledger.EventResult{}, f.eventErr
	}
	return ledger.EventResult{EventID: ev.EventID, Type: ev.Type, Outcome: earn.OutcomeAwarded, Amount: 10}, nil
}

func (f *fakeLedger) Wallet(_ context.Context, userID string) (ledger.WalletView, error) {
	f.gotUserID = userID
	return ledger.WalletView{Balance: 10, Locked: 10}, nil
}

func (f *fakeLedger) Ping(context.Context) error { return f.pingErr }

func (f *fakeLedger) Feed(context.Context, int64, int) ([]ledger.FeedItem, error) { return nil, nil }

func (f *fakeLedger) List(context.Context) ([]killswitch.Switch, error) {
	return []killswitch.Switch{{Key: "earn.rule.post", Off: true, Reason: "abuse wave", ChangedBy: "admin-1", ChangedAt: now}}, f.switchErr
}

func (f *fakeLedger) Set(_ context.Context, c killswitch.Change) (killswitch.Switch, error) {
	f.gotChange = &c
	if f.switchErr != nil {
		return killswitch.Switch{}, f.switchErr
	}
	return killswitch.Switch{Key: c.Key, Off: c.Off, Reason: c.Reason, ChangedBy: c.ActorID, ChangedAt: now}, nil
}

func newServer(l api.Ledger) http.Handler {
	ks, _ := l.(api.KillSwitches)
	ping := func(context.Context) error { return nil }
	if p, ok := l.(interface{ Ping(context.Context) error }); ok {
		ping = p.Ping
	}
	return api.NewRouter(api.Deps{
		Ledger: l, KillSwitches: ks, Ping: ping, Log: slog.New(slog.DiscardHandler),
		Tokens: authn.HS256(jwtSecret), EventsSecret: eventsSecret, AdminSecret: adminSecret,
		Now: func() time.Time { return now },
	})
}

const validEvent = `{"event_id":"ev-1","type":"post.created","occurred_at":"2026-11-23T03:00:00Z",` +
	`"data":{"post_id":"p1","user_id":"u1","place_tagged":true,"new_media_count":1,"caption_length":12,"phone_verified":true}}`

func eventRequest(body string, ts time.Time, secret string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/internal/v1/events", strings.NewReader(body))
	r.Header.Set(api.HeaderEventID, "ev-1")
	r.Header.Set(api.HeaderTimestamp, strconv.FormatInt(ts.Unix(), 10))
	r.Header.Set(api.HeaderSignature, authntest.Sign(secret, ts.Unix(), []byte(body)))
	return r
}

func token(t *testing.T, secret string, claims jwt.MapClaims) string {
	t.Helper()
	s, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func walletRequest(tok string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/buddy-points/wallet", nil)
	if tok != "" {
		r.Header.Set("Authorization", "Bearer "+tok)
	}
	return r
}

func serve(h http.Handler, r *http.Request) (*httptest.ResponseRecorder, map[string]any) {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var body map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	return w, body
}

func keys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// assertError checks status, code and the exact error envelope shape.
func assertError(t *testing.T, res *httptest.ResponseRecorder, body map[string]any, status int, code string) {
	t.Helper()
	if res.Code != status {
		t.Fatalf("status = %d, want %d (body %v)", res.Code, status, body)
	}
	if got := keys(body); !slices.Equal(got, []string{"error", "meta", "success"}) {
		t.Fatalf("envelope keys = %v", got)
	}
	if body["success"] != false {
		t.Errorf("success = %v", body["success"])
	}
	e, _ := body["error"].(map[string]any)
	if got := keys(e); !slices.Equal(got, []string{"code", "details", "fields", "message", "status_code"}) {
		t.Errorf("error keys = %v", got)
	}
	if e["code"] != code || e["status_code"] != float64(status) {
		t.Errorf("error = %v, want code %s", e, code)
	}
	meta, _ := body["meta"].(map[string]any)
	if got := keys(meta); !slices.Equal(got, []string{"method", "path", "request_id", "timestamp"}) {
		t.Errorf("meta keys = %v", got)
	}
	if meta["request_id"] == "" || meta["request_id"] != res.Header().Get("X-Request-Id") {
		t.Errorf("meta.request_id = %v, header %q", meta["request_id"], res.Header().Get("X-Request-Id"))
	}
}

func TestPostEventReturnsLedgerResult(t *testing.T) {
	f := &fakeLedger{}
	res, body := serve(newServer(f), eventRequest(validEvent, now, eventsSecret))
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d, body %v", res.Code, body)
	}
	data, _ := body["data"].(map[string]any)
	if data["outcome"] != earn.OutcomeAwarded || data["amount"] != float64(10) {
		t.Errorf("data = %v", data)
	}
	if f.gotEvent.EventID != "ev-1" || !f.gotEvent.OccurredAt.Equal(now) {
		t.Errorf("ledger got %+v", f.gotEvent)
	}
}

func TestPostEventRejects(t *testing.T) {
	big := `{"event_id":"ev-1","type":"post.created","pad":"` + strings.Repeat("x", api.MaxEventBody) + `"}`
	tests := []struct {
		name   string
		req    func() *http.Request
		status int
		code   string
	}{
		{"bad signature", func() *http.Request { return eventRequest(validEvent, now, "wrong-secret") }, 401, "INVALID_SIGNATURE"},
		{"body changed after signing", func() *http.Request {
			r := eventRequest(validEvent, now, eventsSecret)
			r.Body = io.NopCloser(strings.NewReader(strings.Replace(validEvent, `"u1"`, `"u2"`, 1)))
			return r
		}, 401, "INVALID_SIGNATURE"},
		{"timestamp swapped after signing", func() *http.Request {
			r := eventRequest(validEvent, now, eventsSecret)
			r.Header.Set(api.HeaderTimestamp, strconv.FormatInt(now.Unix()-1, 10))
			return r
		}, 401, "INVALID_SIGNATURE"},
		{"stale timestamp", func() *http.Request { return eventRequest(validEvent, now.Add(-301*time.Second), eventsSecret) }, 401, "INVALID_SIGNATURE"},
		{"body over 64 KiB", func() *http.Request { return eventRequest(big, now, eventsSecret) }, 413, "PAYLOAD_TOO_LARGE"},
		{"X-Event-Id mismatch", func() *http.Request {
			r := eventRequest(validEvent, now, eventsSecret)
			r.Header.Set(api.HeaderEventID, "ev-2")
			return r
		}, 422, "VALIDATION_ERROR"},
		{"malformed JSON", func() *http.Request { return eventRequest(`{"event_id":`, now, eventsSecret) }, 422, "VALIDATION_ERROR"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeLedger{}
			res, body := serve(newServer(f), tc.req())
			assertError(t, res, body, tc.status, tc.code)
			if f.gotEvent.EventID != "" {
				t.Errorf("ledger was called for a rejected request")
			}
		})
	}
}

func TestPostEventUnknownType(t *testing.T) {
	// The real service rejects the type before touching storage, so no repo is needed.
	svc := ledger.NewService(nil, nil, earn.Default, nil)
	body := strings.Replace(validEvent, "post.created", "post.liked", 1)
	res, b := serve(newServer(svc), eventRequest(body, now, eventsSecret))
	assertError(t, res, b, http.StatusUnprocessableEntity, "UNKNOWN_EVENT_TYPE")
}

func TestPostEventAtSizeLimitIsRead(t *testing.T) {
	pad := api.MaxEventBody - len(validEvent) - len(`,"pad":""`)
	body := strings.TrimSuffix(validEvent, "}") + `,"pad":"` + strings.Repeat("x", pad) + `"}`
	if len(body) != api.MaxEventBody {
		t.Fatalf("body is %d bytes", len(body))
	}
	res, b := serve(newServer(&fakeLedger{}), eventRequest(body, now, eventsSecret))
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d, body %v", res.Code, b)
	}
}

func TestWalletAuth(t *testing.T) {
	exp := time.Now().Add(time.Hour).Unix()
	tests := []struct {
		name string
		tok  string
		code string
		msg  string
	}{
		{"no token", "", "AUTHENTICATION_ERROR", "Could not validate credentials"},
		{"wrong secret", token(t, "other", jwt.MapClaims{"sub": "u1", "type": "access", "exp": exp}), "AUTHENTICATION_ERROR", "Could not validate credentials"},
		{"expired", token(t, jwtSecret, jwt.MapClaims{"sub": "u1", "type": "access", "exp": time.Now().Add(-time.Minute).Unix()}), "AUTHENTICATION_ERROR", "Token has expired"},
		{"refresh token", token(t, jwtSecret, jwt.MapClaims{"sub": "u1", "type": "refresh", "exp": exp}), "AUTH_INVALID_TOKEN_TYPE", "Authentication token is not valid for this operation."},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeLedger{}
			res, body := serve(newServer(f), walletRequest(tc.tok))
			assertError(t, res, body, http.StatusUnauthorized, tc.code)
			if msg := body["error"].(map[string]any)["message"]; msg != tc.msg {
				t.Errorf("message = %v, want %q", msg, tc.msg)
			}
			if f.gotUserID != "" {
				t.Errorf("ledger was called")
			}
		})
	}
}

func TestWalletOK(t *testing.T) {
	f := &fakeLedger{}
	tok := token(t, jwtSecret, jwt.MapClaims{"sub": "user-42", "type": "access", "exp": time.Now().Add(time.Hour).Unix()})
	res, body := serve(newServer(f), walletRequest(tok))
	if res.Code != http.StatusOK || body["success"] != true {
		t.Fatalf("status = %d, body %v", res.Code, body)
	}
	if f.gotUserID != "user-42" {
		t.Errorf("user id = %q, want sub", f.gotUserID)
	}
	data, _ := body["data"].(map[string]any)
	if got := keys(data); !slices.Equal(got, []string{"balance", "last_activity_at", "locked", "spendable"}) {
		t.Errorf("data keys = %v", got)
	}
}

func TestHealthz(t *testing.T) {
	res, body := serve(newServer(&fakeLedger{}), httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if res.Code != http.StatusOK || len(body) != 1 || body["status"] != "ok" {
		t.Errorf("healthz = %d %v", res.Code, body)
	}
	res, body = serve(newServer(&fakeLedger{pingErr: errors.New("down")}), httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if res.Code != http.StatusServiceUnavailable || body["status"] == "ok" {
		t.Errorf("healthz with db down = %d %v", res.Code, body)
	}
}

func TestNotFoundIsEnveloped(t *testing.T) {
	res, body := serve(newServer(&fakeLedger{}), httptest.NewRequest(http.MethodGet, "/nope", nil))
	assertError(t, res, body, http.StatusNotFound, "NOT_FOUND")
}

func TestLedgerErrorMapping(t *testing.T) {
	busy := apperr.NewBusy(errors.New("lock timeout"))
	tests := []struct {
		name   string
		err    error
		status int
		code   string
	}{
		{"business error", apperr.Validation("bad"), 422, "VALIDATION_ERROR"},
		{"busy", busy, 503, "SERVICE_BUSY"},
		{"unknown", errors.New("connection reset by peer"), 500, "INTERNAL_SERVER_ERROR"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res, body := serve(newServer(&fakeLedger{eventErr: tc.err}), eventRequest(validEvent, now, eventsSecret))
			assertError(t, res, body, tc.status, tc.code)
			if (tc.status == 503) != (res.Header().Get("Retry-After") != "") {
				t.Errorf("Retry-After = %q", res.Header().Get("Retry-After"))
			}
		})
	}
}

func TestClientGoneIsNot503(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	w := httptest.NewRecorder()
	busy := apperr.NewBusy(errors.New("canceling statement"))
	newServer(&fakeLedger{eventErr: busy}).ServeHTTP(w, eventRequest(validEvent, now, eventsSecret).WithContext(ctx))
	if w.Code != httpx.StatusClientClosedRequest || w.Body.Len() != 0 {
		t.Errorf("got %d %q, want 499 with no body", w.Code, w.Body)
	}
}

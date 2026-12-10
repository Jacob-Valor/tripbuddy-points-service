package dashboard_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/dashboard"
)

var files = fstest.MapFS{
	"index.html":              {Data: []byte("<!doctype html><title>Points</title>")},
	"assets/index-a1b2.js":    {Data: []byte("console.log(1)")},
	"assets/index-a1b2.js.br": {Data: []byte("BR")},
	"assets/index-a1b2.js.gz": {Data: []byte("GZ")},
	"assets/app-c3d4.css":     {Data: []byte("body{}")},
	"favicon.svg":             {Data: []byte("<svg/>")},
}

var cfg = dashboard.RuntimeConfig{BackendURL: "https://api.tripbuddy.la", Environment: "uat", RunbookURL: "https://runbook.example/monitor"}

const identityURL = "https://identity.tripbuddy.la"

func get(t *testing.T, path string, headers ...string) *httptest.ResponseRecorder {
	t.Helper()
	h, err := dashboard.NewHandler(files, cfg, identityURL)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, path, nil)
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res := httptest.NewRecorder()
	h.ServeHTTP(res, req)
	return res
}

func TestSPAFallback(t *testing.T) {
	for _, path := range []string{"/", "/adjustments", "/index.html"} {
		res := get(t, path)
		if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "<title>Points</title>") {
			t.Errorf("%s: %d %q", path, res.Code, res.Body.String())
		}
	}
	// A missing file with an extension is a real 404, not the app shell.
	if res := get(t, "/assets/missing-0000.js"); res.Code != http.StatusNotFound {
		t.Errorf("missing asset: %d", res.Code)
	}
}

func TestAssetsImmutableCache(t *testing.T) {
	res := get(t, "/assets/app-c3d4.css")
	if res.Code != 200 || res.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Errorf("%d cache = %q", res.Code, res.Header().Get("Cache-Control"))
	}
	if ct := res.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/css") {
		t.Errorf("content type = %q", ct)
	}
}

func TestIndexNoCache(t *testing.T) {
	if cc := get(t, "/").Header().Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("cache = %q", cc)
	}
}

func TestSecurityHeaders(t *testing.T) {
	want := map[string]string{
		"Content-Security-Policy": "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; " +
			"font-src 'self'; connect-src 'self' https://api.tripbuddy.la; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'",
		"X-Content-Type-Options":       "nosniff",
		"X-Frame-Options":              "DENY",
		"Referrer-Policy":              "no-referrer",
		"Strict-Transport-Security":    "max-age=63072000; includeSubDomains",
		"Cross-Origin-Opener-Policy":   "same-origin",
		"Cross-Origin-Resource-Policy": "same-origin",
		"Permissions-Policy":           "camera=(), microphone=(), geolocation=(), payment=()",
	}
	for _, path := range []string{"/", "/assets/app-c3d4.css", "/config.json", "/nope.js"} {
		res := get(t, path)
		for k, v := range want {
			if got := res.Header().Get(k); got != v {
				t.Errorf("%s %s = %q, want %q", path, k, got, v)
			}
		}
	}
}

func TestConfigJSONFromEnv(t *testing.T) {
	res := get(t, "/config.json")
	var got map[string]string
	if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["backend_url"] != "https://api.tripbuddy.la" || got["environment"] != "uat" || got["runbook_url"] != "https://runbook.example/monitor" || got["identity_invite_url"] != "" || len(got) != 4 {
		t.Errorf("config = %v", got)
	}
	if res.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("cache = %q", res.Header().Get("Cache-Control"))
	}
}

func TestServesBrotliWhenAccepted(t *testing.T) {
	cases := []struct{ accept, body, encoding string }{
		{"gzip, deflate, br", "BR", "br"},
		{"gzip", "GZ", "gzip"},
		{"", "console.log(1)", ""},
		{"br;q=0, gzip", "GZ", "gzip"},
	}
	for _, c := range cases {
		res := get(t, "/assets/index-a1b2.js", "Accept-Encoding", c.accept)
		if res.Body.String() != c.body || res.Header().Get("Content-Encoding") != c.encoding {
			t.Errorf("accept %q: body %q encoding %q", c.accept, res.Body.String(), res.Header().Get("Content-Encoding"))
		}
		if !strings.Contains(res.Header().Get("Content-Type"), "javascript") || res.Header().Get("Vary") != "Accept-Encoding" {
			t.Errorf("accept %q: type %q vary %q", c.accept, res.Header().Get("Content-Type"), res.Header().Get("Vary"))
		}
	}
}

func TestHealthzNeedsIndex(t *testing.T) {
	if res := get(t, "/healthz"); res.Code != http.StatusOK {
		t.Errorf("healthz = %d", res.Code)
	}
	empty, err := dashboard.NewHandler(fstest.MapFS{".gitkeep": {}}, cfg, identityURL)
	if err != nil {
		t.Fatal(err)
	}
	res := httptest.NewRecorder()
	empty.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if res.Code != http.StatusServiceUnavailable {
		t.Errorf("healthz without a build = %d", res.Code)
	}
}

func TestOnlyGetAndHead(t *testing.T) {
	h, _ := dashboard.NewHandler(files, cfg, identityURL)
	res := httptest.NewRecorder()
	h.ServeHTTP(res, httptest.NewRequest(http.MethodPost, "/", nil))
	if res.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST = %d", res.Code)
	}
}

func TestBadURLsRefused(t *testing.T) {
	if _, err := dashboard.NewHandler(files, cfg, "identity.tripbuddy.la"); err == nil {
		t.Error("relative identity URL accepted")
	}
	if _, err := dashboard.NewHandler(files, dashboard.RuntimeConfig{BackendURL: "api.tripbuddy.la"}, identityURL); err == nil {
		t.Error("relative backend URL accepted")
	}
}

// The staff session calls reach identity unchanged on its own host, with the caller's address
// added to the forwarded chain; every other identity route, the backend's sign-in included, stays
// unreachable through this host.
func TestForwardsStaffSessionCallsToIdentity(t *testing.T) {
	type seen struct{ method, path, host, body, auth, xff string }
	var got []seen
	identity := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = append(got, seen{r.Method, r.URL.Path, r.Host, string(b), r.Header.Get("Authorization"), r.Header.Get("X-Forwarded-For")})
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"success":false,"error":{"code":"AUTHENTICATION_ERROR"}}`))
	}))
	defer identity.Close()
	h, err := dashboard.NewHandler(files, cfg, identity.URL)
	if err != nil {
		t.Fatal(err)
	}
	send := func(method, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(`{"audience":"points-dashboard","totp_code":"123456"}`))
		req.RemoteAddr = "203.0.113.9:4000"
		req.Header.Set("X-Forwarded-For", "198.51.100.7")
		req.Header.Set("Authorization", "Bearer t")
		res := httptest.NewRecorder()
		h.ServeHTTP(res, req)
		return res
	}
	host := strings.TrimPrefix(identity.URL, "http://")
	for _, path := range []string{"/api/v1/auth/staff/session", "/api/v1/auth/staff/refresh", "/api/v1/auth/staff/step-up", "/api/v1/auth/staff/totp/enroll"} {
		got = nil
		res := send(http.MethodPost, path)
		want := seen{"POST", path, host, `{"audience":"points-dashboard","totp_code":"123456"}`, "Bearer t", "198.51.100.7, 203.0.113.9"}
		if len(got) != 1 || got[0] != want {
			t.Errorf("%s reached identity as %+v, want %+v", path, got, want)
		}
		if res.Code != http.StatusUnauthorized || !strings.Contains(res.Body.String(), "AUTHENTICATION_ERROR") {
			t.Errorf("%s answered %d %q, want identity's answer", path, res.Code, res.Body.String())
		}
	}
	got = nil
	for _, c := range []struct{ method, path string }{
		{http.MethodPost, "/api/v1/auth/login"},
		{http.MethodPost, "/api/v1/auth/refresh"},
		{http.MethodPost, "/api/v1/auth/logout"},
		{http.MethodPost, "/api/v1/auth/mfa/totp/challenge"},
		{http.MethodPost, "/api/v1/auth/staff-token"},
		{http.MethodPost, "/api/v1/auth/staff/session/"},
		{http.MethodPut, "/api/v1/auth/staff/session"},
	} {
		if res := send(c.method, c.path); res.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s %s = %d, want 405", c.method, c.path, res.Code)
		}
	}
	if len(got) != 0 {
		t.Errorf("identity reached by %+v", got)
	}
}

func TestIdentityDownIsBadGateway(t *testing.T) {
	h, err := dashboard.NewHandler(files, cfg, "http://127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	res := httptest.NewRecorder()
	h.ServeHTTP(res, httptest.NewRequest(http.MethodPost, "/api/v1/auth/staff/refresh", strings.NewReader("{}")))
	if res.Code != http.StatusBadGateway || !strings.Contains(res.Body.String(), `"code":"IDENTITY_UNAVAILABLE"`) {
		t.Errorf("identity down = %d %s, want 502 IDENTITY_UNAVAILABLE in the envelope", res.Code, res.Body.String())
	}
}

// The browser's cookies and query never reach identity, identity's cookies and security headers
// never reach this origin, and an oversized body is refused before identity sees it.
func TestIdentityForwardKeepsTheOriginClean(t *testing.T) {
	var cookie, query string
	calls := 0
	identity := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		cookie, query = r.Header.Get("Cookie"), r.URL.RawQuery
		_, _ = io.ReadAll(r.Body)
		w.Header().Set("Set-Cookie", "sid=1")
		w.Header().Set("Content-Security-Policy", "default-src *")
		w.WriteHeader(http.StatusOK)
	}))
	defer identity.Close()
	h, err := dashboard.NewHandler(files, cfg, identity.URL)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/staff/session?next=evil", strings.NewReader("{}"))
	req.Header.Set("Cookie", "staff=1")
	res := httptest.NewRecorder()
	h.ServeHTTP(res, req)
	if cookie != "" || query != "" {
		t.Errorf("identity got cookie %q query %q", cookie, query)
	}
	if res.Header().Get("Set-Cookie") != "" || len(res.Header().Values("Content-Security-Policy")) != 1 ||
		strings.Contains(res.Header().Get("Content-Security-Policy"), "default-src *") {
		t.Errorf("identity's headers on this origin: %v", res.Header())
	}

	calls = 0
	big := httptest.NewRequest(http.MethodPost, "/api/v1/auth/staff/session", strings.NewReader(strings.Repeat("x", 65<<10)))
	res = httptest.NewRecorder()
	h.ServeHTTP(res, big)
	if res.Code != http.StatusRequestEntityTooLarge || !strings.Contains(res.Body.String(), `"code":"REQUEST_TOO_LARGE"`) {
		t.Errorf("oversized body = %d %s, want 413 REQUEST_TOO_LARGE", res.Code, res.Body.String())
	}
	if calls > 0 {
		t.Errorf("identity read an oversized body %d times", calls)
	}
}

// The handler's cache rule (assets/ is immutable) and its .br/.gz siblings are Vite's output layout:
// this pins web/vite.config.ts and web/scripts/budget.mjs to what the handler serves.
func TestViteBuildLayoutMatchesHandler(t *testing.T) {
	vite, err := os.ReadFile("../../web/vite.config.ts")
	if err != nil {
		t.Fatal(err)
	}
	budget, err := os.ReadFile("../../web/scripts/budget.mjs")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ file, text, want string }{
		{"web/vite.config.ts", string(vite), `assetsDir: "assets"`},
		{"web/vite.config.ts", string(vite), `algorithms: ["brotliCompress", "gzip"]`},
		{"web/scripts/budget.mjs", string(budget), `(assets\/`},
	} {
		if !strings.Contains(c.text, c.want) {
			t.Errorf("%s no longer contains %q: internal/dashboard serves assets/ as immutable and expects .br/.gz siblings", c.file, c.want)
		}
	}
}

// An identity that accepts the call and never answers is cut off at the deadline with the outage
// answer, instead of holding the sign-in until the server's own timeout drops it.
func TestSilentIdentityTimesOut(t *testing.T) {
	release := make(chan struct{})
	identity := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer identity.Close()
	defer close(release)
	h, err := dashboard.NewHandler(files, cfg, identity.URL)
	if err != nil {
		t.Fatal(err)
	}
	h = dashboard.WithIdentityTimeout(h, 100*time.Millisecond)
	res := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		h.ServeHTTP(res, httptest.NewRequest(http.MethodPost, "/api/v1/auth/staff/session", strings.NewReader("{}")))
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("silent identity held the call past 2 s: no deadline")
	}
	if res.Code != http.StatusBadGateway || !strings.Contains(res.Body.String(), `"code":"IDENTITY_UNAVAILABLE"`) {
		t.Errorf("silent identity = %d %s, want 502 IDENTITY_UNAVAILABLE", res.Code, res.Body.String())
	}
}

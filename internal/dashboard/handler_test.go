package dashboard_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/fstest"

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

func get(t *testing.T, path string, headers ...string) *httptest.ResponseRecorder {
	t.Helper()
	h, err := dashboard.NewHandler(files, cfg)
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
	if got["backend_url"] != "https://api.tripbuddy.la" || got["environment"] != "uat" || got["runbook_url"] != "https://runbook.example/monitor" || len(got) != 3 {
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
	empty, err := dashboard.NewHandler(fstest.MapFS{".gitkeep": {}}, cfg)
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
	h, _ := dashboard.NewHandler(files, cfg)
	res := httptest.NewRecorder()
	h.ServeHTTP(res, httptest.NewRequest(http.MethodPost, "/", nil))
	if res.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST = %d", res.Code)
	}
}

func TestBadBackendURLRefused(t *testing.T) {
	if _, err := dashboard.NewHandler(files, dashboard.RuntimeConfig{BackendURL: "api.tripbuddy.la"}); err == nil {
		t.Error("relative backend URL accepted")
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

// Package dashboard serves the built points dashboard (web/dist): the single-page app with its
// fallback, cache rules, pre-compressed files, security headers and the runtime /config.json
// (AdminDashboard draft 1 §4.4–4.5), and forwards the staff session calls to identity. It knows no
// domain and holds no secrets.
package dashboard

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
)

// RuntimeConfig is what the browser app reads from /config.json, so one image runs in every environment.
type RuntimeConfig struct {
	BackendURL  string `json:"backend_url"` // staff sign-in (tripbuddy-backend /api/v1/auth/login and refresh)
	Environment string `json:"environment"`
	RunbookURL  string `json:"runbook_url"` // the on-call runbook link the screens show (RUNBOOK_URL, as in the Telegram alerts)
	// IdentityInviteURL is identity's Founding Creator invite page (IDENTITY_INVITE_URL); empty while identity has none.
	IdentityInviteURL string `json:"identity_invite_url"`
}

const (
	cacheImmutable = "public, max-age=31536000, immutable"
	cacheNo        = "no-cache"
	// identityTimeout bounds a whole identity call (connect, answer, body), well inside the
	// server's 30 s WriteTimeout so staff see the outage text; maxIdentityBody caps a staff session
	// body (a code and a refresh token are a few hundred bytes).
	identityTimeout = 10 * time.Second
	maxIdentityBody = 64 << 10
)

// identityPaths are identity's staff session routes (identity draft 3 §6.1, ID26): open the
// session with a TOTP code, renew it, step up, enrol an authenticator. The browser sends them to this
// host and they are forwarded to identity's staff-only host, so it needs no CORS; no other identity
// route is reachable here.
var identityPaths = map[string]bool{
	"/api/v1/auth/staff/session":     true,
	"/api/v1/auth/staff/refresh":     true,
	"/api/v1/auth/staff/step-up":     true,
	"/api/v1/auth/staff/totp/enroll": true,
}

type handler struct {
	files    fs.FS
	headers  map[string]string
	config   []byte
	identity http.Handler
	timeout  time.Duration // identityTimeout; tests shorten it
}

// NewHandler serves files (the dist folder) and forwards identityPaths to identityURL. The CSP
// allows connections to this origin and the backend only.
func NewHandler(files fs.FS, cfg RuntimeConfig, identityURL string) (http.Handler, error) {
	backend, err := absolute("BACKEND_URL", cfg.BackendURL)
	if err != nil {
		return nil, err
	}
	identity, err := absolute("IDENTITY_URL", identityURL)
	if err != nil {
		return nil, err
	}
	conf, err := json.Marshal(cfg)
	if err != nil {
		return nil, err
	}
	own := map[string]string{
		"Content-Security-Policy": "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; " +
			"font-src 'self'; connect-src 'self' " + backend.Scheme + "://" + backend.Host + "; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'",
		"X-Content-Type-Options":       "nosniff",
		"X-Frame-Options":              "DENY",
		"Referrer-Policy":              "no-referrer",
		"Strict-Transport-Security":    "max-age=63072000; includeSubDomains",
		"Cross-Origin-Opener-Policy":   "same-origin",
		"Cross-Origin-Resource-Policy": "same-origin",
		"Permissions-Policy":           "camera=(), microphone=(), geolocation=(), payment=()",
	}
	return &handler{files: files, config: conf, identity: forward(identity, own), headers: own, timeout: identityTimeout}, nil
}

func absolute(name, raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, fmt.Errorf("dashboard: %s must be an absolute http(s) URL", name)
	}
	return u, nil
}

// forward sends a request to identity with the host's name and the caller's address chain. An
// unreachable or silent identity answers 502 IDENTITY_UNAVAILABLE in the API envelope. The browser
// sends no cookie and no query here, so none is passed on; identity's cookies and security headers
// stay off this origin (own: the headers this host sets).
func forward(identity *url.URL, own map[string]string) http.Handler {
	return &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(identity)
			r.Out.URL.RawQuery = ""
			r.Out.Header.Del("Cookie")
			// The inbound chain is kept because ingress-nginx overwrites X-Forwarded-For with the
			// real peer (use-forwarded-headers off, its default). Identity trusts the chain only from
			// its own proxy, so it records this pod's address until its proxy trusts ours (#69 notes).
			r.Out.Header["X-Forwarded-For"] = r.In.Header["X-Forwarded-For"]
			r.SetXForwarded()
		},
		ModifyResponse: func(res *http.Response) error {
			res.Header.Del("Set-Cookie")
			for k := range own {
				res.Header.Del(k)
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			slog.ErrorContext(r.Context(), "identity unreachable", slog.String("path", r.URL.Path), slog.Any("error", err))
			httpx.WriteError(w, r, httpx.NewError(http.StatusBadGateway, "IDENTITY_UNAVAILABLE", "sign-in is unavailable; try again in a minute"))
		},
	}
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	for k, v := range h.headers {
		w.Header().Set(k, v)
	}
	if r.Method == http.MethodPost && identityPaths[r.URL.Path] {
		// Read whole first, so an oversized body is refused before identity sees any of it.
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxIdentityBody))
		if err != nil {
			httpx.WriteError(w, r, httpx.NewError(http.StatusRequestEntityTooLarge, "REQUEST_TOO_LARGE", "the sign-in request is too large"))
			return
		}
		r.Body, r.ContentLength = io.NopCloser(bytes.NewReader(body)), int64(len(body))
		ctx, cancel := context.WithTimeout(r.Context(), h.timeout)
		defer cancel()
		h.identity.ServeHTTP(w, r.WithContext(ctx))
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	p := path.Clean("/" + r.URL.Path)
	switch p {
	case "/healthz":
		h.healthz(w)
	case "/config.json":
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(h.config)
	default:
		h.serveFile(w, r, strings.TrimPrefix(p, "/"))
	}
}

func (h *handler) built(w http.ResponseWriter) bool {
	if _, err := fs.Stat(h.files, "index.html"); err != nil {
		http.Error(w, "dashboard not built: no index.html in the image", http.StatusServiceUnavailable)
		return false
	}
	return true
}

// healthz is 503 when the image was built without the app.
func (h *handler) healthz(w http.ResponseWriter) {
	if h.built(w) {
		_, _ = w.Write([]byte("ok"))
	}
}

func (h *handler) serveFile(w http.ResponseWriter, r *http.Request, name string) {
	if name == "" || name == "index.html" {
		h.serveIndex(w, r)
		return
	}
	if st, err := fs.Stat(h.files, name); err != nil || st.IsDir() {
		// Client-side routes have no extension and get the app; missing files are a real 404.
		if path.Ext(name) == "" {
			h.serveIndex(w, r)
			return
		}
		http.NotFound(w, r)
		return
	}
	if strings.HasPrefix(name, "assets/") {
		w.Header().Set("Cache-Control", cacheImmutable)
	} else {
		w.Header().Set("Cache-Control", cacheNo)
	}
	h.writeFile(w, r, name)
}

func (h *handler) serveIndex(w http.ResponseWriter, r *http.Request) {
	if !h.built(w) {
		return
	}
	w.Header().Set("Cache-Control", cacheNo)
	h.writeFile(w, r, "index.html")
}

// writeFile sends name, or its .br / .gz sibling when the browser accepts it (Vite writes both).
func (h *handler) writeFile(w http.ResponseWriter, r *http.Request, name string) {
	ctype := mime.TypeByExtension(path.Ext(name))
	if ctype == "" {
		ctype = "application/octet-stream"
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Vary", "Accept-Encoding")
	send := name
	for _, enc := range []struct{ token, ext string }{{"br", ".br"}, {"gzip", ".gz"}} {
		if accepts(r.Header.Get("Accept-Encoding"), enc.token) {
			if _, err := fs.Stat(h.files, name+enc.ext); err == nil {
				w.Header().Set("Content-Encoding", enc.token)
				send = name + enc.ext
				break
			}
		}
	}
	data, err := fs.ReadFile(h.files, send)
	if err != nil {
		http.Error(w, fmt.Sprintf("read %s", name), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Length", fmt.Sprint(len(data)))
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(data) //nolint:gosec // bytes of a file built into the image, never request data
}

// accepts reports whether an Accept-Encoding header allows token (q=0 means no).
func accepts(header, token string) bool {
	for part := range strings.SplitSeq(header, ",") {
		name, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		if !strings.EqualFold(strings.TrimSpace(name), token) {
			continue
		}
		q, hasQ := strings.CutPrefix(strings.ReplaceAll(strings.TrimSpace(params), " ", ""), "q=")
		weight, err := strconv.ParseFloat(q, 64)
		return !hasQ || err != nil || weight > 0
	}
	return false
}

// Package dashboard serves the built points dashboard (web/dist): the single-page app with its
// fallback, cache rules, pre-compressed files, security headers and the runtime /config.json
// (AdminDashboard draft 1 §4.4–4.5). It knows no domain and holds no secrets.
package dashboard

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
)

// RuntimeConfig is what the browser app reads from /config.json, so one image runs in every environment.
type RuntimeConfig struct {
	BackendURL  string `json:"backend_url"` // staff sign-in (tripbuddy-backend)
	Environment string `json:"environment"`
	RunbookURL  string `json:"runbook_url"` // the on-call runbook link the screens show (RUNBOOK_URL, as in the Telegram alerts)
}

const (
	cacheImmutable = "public, max-age=31536000, immutable"
	cacheNo        = "no-cache"
)

type handler struct {
	files   fs.FS
	headers map[string]string
	config  []byte
}

// NewHandler serves files (the dist folder). The CSP allows connections to this origin and the backend only.
func NewHandler(files fs.FS, cfg RuntimeConfig) (http.Handler, error) {
	u, err := url.Parse(cfg.BackendURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, errors.New("dashboard: BACKEND_URL must be an absolute http(s) URL")
	}
	conf, err := json.Marshal(cfg)
	if err != nil {
		return nil, err
	}
	backend := u.Scheme + "://" + u.Host
	return &handler{files: files, config: conf, headers: map[string]string{
		"Content-Security-Policy": "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; " +
			"font-src 'self'; connect-src 'self' " + backend + "; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'",
		"X-Content-Type-Options":       "nosniff",
		"X-Frame-Options":              "DENY",
		"Referrer-Policy":              "no-referrer",
		"Strict-Transport-Security":    "max-age=63072000; includeSubDomains",
		"Cross-Origin-Opener-Policy":   "same-origin",
		"Cross-Origin-Resource-Policy": "same-origin",
		"Permissions-Policy":           "camera=(), microphone=(), geolocation=(), payment=()",
	}}, nil
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	for k, v := range h.headers {
		w.Header().Set(k, v)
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

// built reports whether the image holds the app (index.html); when it does not, it answers 503.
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

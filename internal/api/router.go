// Package api wires the HTTP routes (chi) onto the domain services. One file per feature:
// events.go, wallet.go, admin_switches.go; this file holds the router, health and error mapping.
package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/paperplanehq/tripbuddy-points-service/internal/killswitch"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/authn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
)

// MaxEventBody caps signed internal request bodies (events and admin calls).
const MaxEventBody = 64 << 10

// Ledger is what the event, wallet and health handlers need from *ledger.Service.
type Ledger interface {
	HandleEvent(ctx context.Context, ev ledger.Event, raw []byte) (ledger.EventResult, error)
	Wallet(ctx context.Context, userID string) (ledger.WalletView, error)
	Ping(ctx context.Context) error
	Feed(ctx context.Context, after int64, limit int) ([]ledger.FeedItem, error)
}

// TokenVerifier checks user access tokens: authn.HS256 today, authn.KeySet once JWKS_URL is set.
type TokenVerifier interface {
	Verify(ctx context.Context, raw string) (authn.Claims, error)
}

// KillSwitches is what the admin handlers need from *killswitch.Service.
type KillSwitches interface {
	List(ctx context.Context) ([]killswitch.Switch, error)
	Set(ctx context.Context, c killswitch.Change) (killswitch.Switch, error)
}

// Deps are the router's collaborators.
type Deps struct {
	Ledger       Ledger
	KillSwitches KillSwitches
	Log          *slog.Logger
	Tokens       TokenVerifier
	EventsSecret string
	AdminSecret  string
	Now          func() time.Time // nil = time.Now
}

type server struct{ Deps }

// NewRouter returns the service's HTTP handler.
func NewRouter(d Deps) http.Handler {
	if d.Now == nil {
		d.Now = time.Now
	}
	s := &server{d}
	r := chi.NewRouter()
	r.Use(httpx.WithRequestID, s.logRequests, s.recoverPanics)
	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteError(w, r, httpx.NewError(http.StatusNotFound, "NOT_FOUND", "Resource not found"))
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteError(w, r, httpx.NewError(http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Method not allowed"))
	})

	r.Get("/healthz", s.healthz)
	r.Post("/internal/v1/events", s.postEvent)
	r.Get("/internal/v1/kill-switches", s.listKillSwitches)
	r.Get("/internal/v1/feed", s.getFeed)
	r.Put("/internal/v1/kill-switches/{key}", s.putKillSwitch)
	r.With(s.requireUser).Get("/api/v1/buddy-points/wallet", s.getWallet)
	return r
}

var errBusy = httpx.NewError(http.StatusServiceUnavailable, "SERVICE_BUSY", "The ledger is busy; retry the request")

func validation(field, msg string) *httpx.Error {
	e := httpx.NewError(http.StatusUnprocessableEntity, "VALIDATION_ERROR", msg)
	if field != "" {
		e.Fields = []httpx.FieldError{{Field: field, Message: msg}}
	}
	return e
}

func (s *server) healthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.Ledger.Ping(ctx); err != nil {
		s.Log.WarnContext(r.Context(), "healthz: database ping failed", slog.Any("error", err))
		httpx.WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable"})
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// StatusClientClosedRequest is logged (nginx's 499) when the caller went away before the answer.
const StatusClientClosedRequest = 499

func clientGone(r *http.Request) bool { return r.Context().Err() != nil }

// writeDomainError: client gone → 499, no body (nothing to answer, not a server fault); a domain
// *Error (ledger, killswitch) → 422 with its code; ErrBusy → 503 SERVICE_BUSY (retryable); else 500.
func (s *server) writeDomainError(w http.ResponseWriter, r *http.Request, err error) {
	if clientGone(r) {
		s.Log.InfoContext(r.Context(), "client went away", slog.String("request_id", httpx.RequestID(r.Context())), slog.Any("error", err))
		w.WriteHeader(StatusClientClosedRequest)
		return
	}
	var le *ledger.Error
	if errors.As(err, &le) {
		httpx.WriteError(w, r, httpx.NewError(http.StatusUnprocessableEntity, le.Code, le.Message))
		return
	}
	var ke *killswitch.Error
	if errors.As(err, &ke) {
		httpx.WriteError(w, r, httpx.NewError(http.StatusUnprocessableEntity, ke.Code, ke.Message))
		return
	}
	if errors.Is(err, ledger.ErrBusy) || errors.Is(err, killswitch.ErrBusy) {
		w.Header().Set("Retry-After", "1")
		httpx.WriteError(w, r, errBusy)
		return
	}
	s.Log.ErrorContext(r.Context(), "request failed", slog.Any("error", err), slog.String("request_id", httpx.RequestID(r.Context())))
	httpx.WriteError(w, r, err)
}

// logRequests logs one line per request: no bodies, headers or query strings (tokens and signatures live there).
func (s *server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r)
		s.Log.LogAttrs(r.Context(), slog.LevelInfo, "request",
			slog.String("request_id", httpx.RequestID(r.Context())),
			slog.String("method", r.Method),
			slog.String("path", r.URL.Path),
			slog.Int("status", ww.Status()),
			slog.Duration("duration", time.Since(start)),
		)
	})
}

func (s *server) recoverPanics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler { //nolint:errorlint // sentinel compared by identity, as net/http does
					panic(v)
				}
				s.Log.ErrorContext(r.Context(), "panic", slog.Any("panic", v), slog.String("request_id", httpx.RequestID(r.Context())))
				httpx.WriteError(w, r, nil)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

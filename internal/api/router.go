// Package api wires the HTTP routes (chi) onto the domain services. One file per feature:
// events.go, wallet.go, feed.go, admin_switches.go; signed.go holds the signed-call plumbing they
// share, and this file the router and the validation helper. Errors are answered by httpx.Fail.
package api

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/killswitch"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/authn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
)

// Ledger is what the event, wallet and feed handlers need from *ledger.Service.
type Ledger interface {
	HandleEvent(ctx context.Context, ev ledger.Event, raw []byte) (ledger.EventResult, error)
	Wallet(ctx context.Context, userID string) (ledger.WalletView, error)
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
	Ping         func(ctx context.Context) error // the database, for /healthz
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
	r.Use(httpx.WithRequestID, httpx.LogRequests(s.Log), httpx.RecoverPanics(s.Log))
	r.NotFound(httpx.NotFound)
	r.MethodNotAllowed(httpx.MethodNotAllowed)

	r.Get("/healthz", httpx.Healthz(s.Log, s.Ping))
	r.Post("/internal/v1/events", s.postEvent)
	r.Get("/internal/v1/kill-switches", s.listKillSwitches)
	r.Get("/internal/v1/feed", s.getFeed)
	r.Put("/internal/v1/kill-switches/{key}", s.putKillSwitch)
	r.With(s.requireUser).Get("/api/v1/buddy-points/wallet", s.getWallet)
	return r
}

// fieldError is a 422 that names the input field it is about. An error with no field is
// apperr.Validation, answered by httpx.Fail like every domain error.
func fieldError(field, msg string) *httpx.Error {
	e := httpx.NewError(http.StatusUnprocessableEntity, "VALIDATION_ERROR", msg)
	e.Fields = []httpx.FieldError{{Field: field, Message: msg}}
	return e
}

// Package api wires the HTTP routes (chi) onto the domain services. One file per feature:
// events.go, wallet.go, creator_points.go, feed.go, admin_switches.go; signed.go holds the guard every /internal route
// sits behind, and this file the router and the validation helper. Errors are answered by httpx.Fail.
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

type Ledger interface {
	HandleEvent(ctx context.Context, ev ledger.Event, raw []byte) (ledger.EventResult, error)
	Wallet(ctx context.Context, userID string) (ledger.WalletView, error)
	Feed(ctx context.Context, after int64, limit int) ([]ledger.FeedItem, error)
}

// TokenVerifier checks user access tokens: authn.HS256 today, authn.KeySet once JWKS_URL is set.
type TokenVerifier interface {
	Verify(ctx context.Context, raw string) (authn.Claims, error)
}

type KillSwitches interface {
	List(ctx context.Context) ([]killswitch.Switch, error)
	Set(ctx context.Context, c killswitch.Change) (killswitch.Switch, error)
}

type Deps struct {
	Ledger       Ledger
	KillSwitches KillSwitches
	Creator      CreatorPoints
	Ping         func(ctx context.Context) error // the database, for /healthz
	Log          *slog.Logger
	Tokens       TokenVerifier
	EventsSecret string
	AdminSecret  string
	Nonces       authn.Nonces     // used X-Nonce values, shared by every replica (pgnonces)
	Now          func() time.Time // nil = time.Now
}

type server struct{ Deps }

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
	r.With(s.requireUser).Get("/api/v1/buddy-points/wallet", s.getWallet)
	r.Route("/api/v1/creator/points", s.creatorRoutes)

	events := authn.NewVerifier(callerEvents, s.EventsSecret, s.Nonces, s.Now)
	admin := authn.NewVerifier(callerAdmin, s.AdminSecret, s.Nonces, s.Now)
	signed := []struct {
		method, pattern string
		verifier        *authn.Verifier
		handler         http.HandlerFunc
	}{
		{http.MethodPost, "/internal/v1/events", events, s.postEvent},
		{http.MethodGet, "/internal/v1/feed", events, s.getFeed},
		{http.MethodGet, "/internal/v1/kill-switches", admin, s.listKillSwitches},
		{http.MethodPut, "/internal/v1/kill-switches/{key}", admin, s.putKillSwitch},
	}
	verifiers := map[string]*authn.Verifier{}
	// Every /internal route is registered here, behind requireSigned (TestInternalRoutesRequireSignature).
	r.Group(func(r chi.Router) {
		r.Use(s.requireSigned(verifiers))
		for _, rt := range signed {
			verifiers[rt.method+" "+rt.pattern] = rt.verifier
			r.Method(rt.method, rt.pattern, rt.handler)
		}
	})
	return r
}

// fieldError is a 422 that names the input field it is about. An error with no field is
// apperr.Validation, answered by httpx.Fail like every domain error.
func fieldError(field, msg string) *httpx.Error {
	e := httpx.NewError(http.StatusUnprocessableEntity, "VALIDATION_ERROR", msg)
	e.Fields = []httpx.FieldError{{Field: field, Message: msg}}
	return e
}

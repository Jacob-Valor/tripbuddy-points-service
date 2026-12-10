// Package public mounts the routes cmd/api serves: each module's handlers behind the guard from
// internal/auth. It holds no route logic; errors are answered by httpx.Fail in the handlers.
package public

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/auth"
	creatorcashhttp "github.com/paperplanehq/tripbuddy-points-service/internal/creatorcash/handler"
	"github.com/paperplanehq/tripbuddy-points-service/internal/killswitch"
	killswitchhttp "github.com/paperplanehq/tripbuddy-points-service/internal/killswitch/handler"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	ledgerhttp "github.com/paperplanehq/tripbuddy-points-service/internal/ledger/handler"
	"github.com/paperplanehq/tripbuddy-points-service/internal/monitor"
	monitorhttp "github.com/paperplanehq/tripbuddy-points-service/internal/monitor/handler"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
)

type Ledger interface {
	HandleEvent(ctx context.Context, ev ledger.Event, raw []byte) (ledger.EventResult, error)
	Wallet(ctx context.Context, userID string) (ledger.WalletView, error)
	Feed(ctx context.Context, after int64, limit int) ([]ledger.FeedItem, error)
	UserEntries(ctx context.Context, userID string, before int64, limit int) ([]ledger.FeedEntry, error)
	Streak(ctx context.Context, userID string) (ledger.StreakView, error)
	StreakReminders(ctx context.Context, after string, limit int) (ledger.ReminderPage, error)
}

// Vouchers is the app's voucher routes (ledger.Vouchers, intent 0034).
type Vouchers = ledgerhttp.Vouchers

type KillSwitches interface {
	List(ctx context.Context) ([]killswitch.Switch, error)
	Set(ctx context.Context, c killswitch.Change) (killswitch.Switch, error)
}

// Alerts records alerts other services report (monitor.Ingest); cmd/monitor delivers them.
type Alerts interface {
	Report(ctx context.Context, r monitor.Report) (monitor.ReportResult, error)
}

type Deps struct {
	Ledger       Ledger
	Vouchers     Vouchers // nil: the voucher routes answer 404 (tests of other routes)
	KillSwitches KillSwitches
	Alerts       Alerts
	Ping         func(ctx context.Context) error // the database, for /healthz
	Log          *slog.Logger
	Tokens       auth.Tokens // user access tokens: auth.HS256 today, auth.KeySet once JWKS_URL is set
	EventsSecret string
	AdminSecret  string
	Nonces       auth.Nonces      // used X-Nonce values, shared by every replica (pgnonces)
	Now          func() time.Time // nil = time.Now
	CreatorCash  creatorcashhttp.Months
}

// Callers, one per secret; a nonce is single-use within its caller (request_nonces.caller).
const (
	callerEvents = "events" // EVENTS_SECRET: the Python relay and the backend feed reader
	callerAdmin  = "admin"  // ADMIN_SECRET: tripbuddy-backend admin calls
)

func NewRouter(d Deps) http.Handler {
	if d.Now == nil {
		d.Now = time.Now
	}
	ledgerRoutes := ledgerhttp.Public{Ledger: d.Ledger, Log: d.Log}
	switchRoutes := killswitchhttp.Internal{Switches: d.KillSwitches, Log: d.Log}
	alertRoutes := monitorhttp.Internal{Reports: d.Alerts, Log: d.Log}

	r := chi.NewRouter()
	r.Use(httpx.WithRequestID, httpx.LogRequests(d.Log), httpx.RecoverPanics(d.Log))
	r.NotFound(httpx.NotFound)
	r.MethodNotAllowed(httpx.MethodNotAllowed)

	r.Get("/healthz", httpx.Healthz(d.Log, d.Ping))
	r.With(auth.RequireUser(d.Tokens)).Get("/api/v1/buddy-points/wallet", ledgerRoutes.GetWallet)
	if d.Vouchers != nil {
		user := ledgerhttp.UserRoutes{Vouchers: d.Vouchers, History: d.Ledger, Log: d.Log}
		r.Group(func(r chi.Router) {
			r.Use(auth.RequireUser(d.Tokens))
			r.Get("/api/v1/buddy-points/history", user.GetHistory)
			r.Get("/api/v1/buddy-points/vouchers", user.GetVouchers)
			r.Post("/api/v1/buddy-points/vouchers", user.PostVoucher)
			r.Post("/api/v1/buddy-points/vouchers/{voucherID}/cancel", user.PostCancel)
			r.Post("/api/v1/buddy-points/vouchers/redeem", user.PostRedeem)
		})
	}
	r.With(auth.RequireUser(d.Tokens)).Get("/api/v1/buddy-points/streak", ledgerRoutes.GetStreak)
	r.With(auth.RequireUser(d.Tokens)).Get("/api/v1/creator-cash/months/{month}", creatorcashhttp.Public{Months: d.CreatorCash, Log: d.Log}.Month)

	events := auth.NewVerifier(callerEvents, d.EventsSecret, d.Nonces, d.Now)
	admin := auth.NewVerifier(callerAdmin, d.AdminSecret, d.Nonces, d.Now)
	signed := []struct {
		method, pattern string
		verifier        *auth.Verifier
		handler         http.HandlerFunc
	}{
		{http.MethodPost, "/internal/v1/events", events, ledgerRoutes.PostEvent},
		{http.MethodGet, "/internal/v1/feed", events, ledgerRoutes.GetFeed},
		{http.MethodGet, "/internal/v1/streak-reminders", events, ledgerRoutes.GetStreakReminders},
		{http.MethodGet, "/internal/v1/kill-switches", admin, switchRoutes.List},
		{http.MethodPut, "/internal/v1/kill-switches/{key}", admin, switchRoutes.Put},
		{http.MethodPost, "/internal/v1/alerts", admin, alertRoutes.Post},
	}
	verifiers := map[string]*auth.Verifier{}
	// Every /internal route is registered here, behind RequireSigned (TestInternalRoutesRequireSignature).
	r.Group(func(r chi.Router) {
		r.Use(auth.RequireSigned(verifiers, d.Log))
		for _, rt := range signed {
			verifiers[rt.method+" "+rt.pattern] = rt.verifier
			r.Method(rt.method, rt.pattern, rt.handler)
		}
	})
	return r
}

// Package adminapi is the staff API behind the points dashboard (cmd/admin): adjustments, kill
// switches, wallet lookup and alerts. Every route needs a backend staff token (EdDSA, aud
// points-dashboard) with the route's bp.* permission; the actor is always the token's subject, and
// each subject has its own read and write budget (Limits).
package adminapi

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/adjust"
	"github.com/paperplanehq/tripbuddy-points-service/internal/audit"
	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/killswitch"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/monitor"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/authn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/ratelimit"
	"github.com/paperplanehq/tripbuddy-points-service/internal/report"
)

const Audience = "points-dashboard"

// Permissions carried in the token's bp claim.
const (
	PermRead       = "bp.read"
	PermAdjust     = "bp.adjust"
	PermApprove    = "bp.approve"
	PermKillSwitch = "bp.kill_switch"
	PermReport     = "bp.report"
)

type Tokens interface {
	Verify(ctx context.Context, raw string) (authn.Claims, error)
}

type Adjustments interface {
	Request(ctx context.Context, n adjust.NewRequest) (adjust.Request, error)
	Approve(ctx context.Context, id, approver string) (adjust.Request, error)
	Reject(ctx context.Context, id, approver, reason string) (adjust.Request, error)
	Get(ctx context.Context, id string) (adjust.Request, error)
	List(ctx context.Context, f adjust.Filter) ([]adjust.Request, error)
}

type Wallets interface {
	Wallet(ctx context.Context, userID string) (ledger.WalletView, error)
	UserEntries(ctx context.Context, userID string, before int64, limit int) ([]ledger.FeedEntry, error)
}

type KillSwitches interface {
	List(ctx context.Context) ([]killswitch.Switch, error)
	Set(ctx context.Context, c killswitch.Change) (killswitch.Switch, error)
}

type Alerts interface {
	ActiveAlerts(ctx context.Context) ([]monitor.Alert, error)
}

// Reports reads stored monthly runs; cmd/report makes them, this API never does.
type Reports interface {
	List(ctx context.Context) ([]report.Run, error)
	Get(ctx context.Context, month time.Time) (report.Run, bool, error)
}

// Policy is the settings the services behind Deps were built with; cmd/admin passes the same values
// to both, and /me tells the dashboard exactly these.
type Policy struct {
	Adjust adjust.Settings
	Earn   earn.Settings // what the ledger runs with
	Report report.Settings
}

// Limits are the per-staff-user budgets, keyed by the verified token's sub: one for writes
// (anything but GET and HEAD), one for reads, on the Deps.Now clock. The buckets live in this
// process, so with 2 replicas a user gets up to twice each budget; accepted, as the staff ingress
// also caps 5 rps. Unauthenticated calls never reach them (the ingress limits those).
type Limits struct {
	Writes ratelimit.Rule
	Reads  ratelimit.Rule
}

// StaffAuth is how strongly staff must have proved who they are (T36, ID13).
type StaffAuth struct {
	// RequireTOTP refuses every staff token whose amr lacks totp (STAFF_REQUIRE_TOTP).
	RequireTOTP bool
	// StepUpMaxAge is the oldest auth_time accepted for a step-up action (STEP_UP_MAX_AGE).
	StepUpMaxAge time.Duration
}

type Deps struct {
	Tokens       Tokens
	Staff        StaffAuth
	Now          func() time.Time // the clock auth_time is measured against
	Adjustments  Adjustments
	Policy       Policy
	Wallets      Wallets
	KillSwitches KillSwitches
	Alerts       Alerts
	Reports      Reports
	Limits       Limits
	Ping         func(ctx context.Context) error
	Log          *slog.Logger
}

type server struct {
	Deps
	writes, reads *ratelimit.Limiter
}

// MaxBody caps staff request bodies; every body here is a few fields.
const MaxBody = 16 << 10

func NewRouter(d Deps) http.Handler {
	s := &server{Deps: d, writes: ratelimit.New(d.Limits.Writes, d.Now), reads: ratelimit.New(d.Limits.Reads, d.Now)}
	r := chi.NewRouter()
	r.Use(httpx.WithRequestID, httpx.LogRequests(d.Log), httpx.RecoverPanics(d.Log))
	r.NotFound(httpx.NotFound)
	r.MethodNotAllowed(httpx.MethodNotAllowed)
	r.Get("/healthz", httpx.Healthz(s.Log, s.Ping))

	r.Route("/api/v1/admin", func(r chi.Router) {
		r.Use(s.requireStaff, s.limit)
		r.With(s.need(PermRead)).Get("/me", s.me)
		r.With(s.need(PermRead)).Get("/adjustments", s.listAdjustments)
		r.With(s.need(PermRead)).Get("/adjustments/{id}", s.getAdjustment)
		r.With(s.need(PermAdjust)).Post("/adjustments", s.createAdjustment)
		r.With(s.need(PermApprove), s.stepUp).Post("/adjustments/{id}/approve", s.approveAdjustment)
		r.With(s.need(PermApprove), s.stepUp).Post("/adjustments/{id}/reject", s.rejectAdjustment)
		r.With(s.need(PermRead)).Get("/kill-switches", s.listKillSwitches)
		r.With(s.need(PermKillSwitch)).Put("/kill-switches/{key}", s.putKillSwitch)
		r.With(s.need(PermRead)).Get("/wallets/{userID}", s.getWallet)
		r.With(s.need(PermRead)).Get("/alerts", s.listAlerts)
		r.With(s.need(PermReport)).Get("/reports", s.listReports)
		r.With(s.need(PermReport)).Get("/reports/{month}.csv", s.downloadReport)
	})
	return r
}

type claimsKey struct{}

func claims(r *http.Request) authn.Claims {
	c, _ := r.Context().Value(claimsKey{}).(authn.Claims)
	return c
}

var (
	errForbidden   = apperr.New(apperr.Forbidden, "FORBIDDEN", "You do not have permission for this action")
	errMFARequired = apperr.New(apperr.Forbidden, "MFA_REQUIRED", "Sign in with your authenticator code to use the dashboard")
	errStepUp      = apperr.New(apperr.Forbidden, "STEP_UP_REQUIRED", "Confirm with your authenticator code and try again")
)

// requireStaff accepts only staff tokens issued for this dashboard, with a session id (ID7); app
// user tokens and other services' staff tokens are refused. With RequireTOTP, a token signed in
// without TOTP is refused too (T36), even though identity should never have issued it.
func (s *server) requireStaff(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || raw == "" {
			httpx.WriteError(w, r, httpx.ErrUnauthenticated)
			return
		}
		c, err := s.Tokens.Verify(r.Context(), raw)
		if err != nil || !c.HasAudience(Audience) || c.SessionID == "" {
			httpx.WriteError(w, r, httpx.ErrUnauthenticated)
			return
		}
		if s.Staff.RequireTOTP && !c.HasAMR("totp") {
			httpx.Fail(w, r, s.Log, errMFARequired)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), claimsKey{}, c)))
	})
}

// limit spends one token of the caller's read or write budget; it runs after requireStaff, so the
// key is a verified subject. A request refused for permission or step-up still spends its token.
func (s *server) limit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		l, budget := s.writes, "write"
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			l, budget = s.reads, "read"
		}
		sub := claims(r).Subject
		if ok, wait := l.Allow(sub); !ok {
			s.Log.WarnContext(r.Context(), "staff rate limited", slog.String("staff", sub), slog.String("budget", budget),
				slog.Duration("retry_after", wait), slog.String("request_id", httpx.RequestID(r.Context())))
			httpx.TooManyRequests(w, r, wait)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// freshAuth is the step-up rule (ID13): the person proved who they are at most StepUpMaxAge ago.
// A token without auth_time never passes.
func (s *server) freshAuth(r *http.Request) error {
	at := claims(r).AuthTime
	if at.IsZero() || s.Now().Sub(at) > s.Staff.StepUpMaxAge {
		return errStepUp
	}
	return nil
}

// stepUp guards a route whose every call needs freshAuth (approve, reject).
func (s *server) stepUp(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := s.freshAuth(r); err != nil {
			httpx.Fail(w, r, s.Log, err)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *server) need(perm string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !claims(r).Has(perm) {
				httpx.Fail(w, r, s.Log, errForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// settingsView is the policy the dashboard shows staff before the server enforces it. Each value is
// the one the services run with (Deps.Policy), or the adjust and audit constants.
type settingsView struct {
	ApprovalThreshold int   `json:"approval_threshold"`
	MaxAmount         int   `json:"max_amount"`
	MinReasonLen      int   `json:"min_reason_len"`
	PointValueLAK     int64 `json:"point_value_lak"`
	LockDays          int   `json:"lock_days"`
}

type meView struct {
	Subject     string       `json:"subject"`
	Permissions []string     `json:"permissions"`
	ExpiresAt   time.Time    `json:"expires_at"`
	Settings    settingsView `json:"settings"`
}

func (s *server) me(w http.ResponseWriter, r *http.Request) {
	c := claims(r)
	perms := c.Permissions
	if perms == nil {
		perms = []string{}
	}
	httpx.WriteSuccess(w, r, http.StatusOK, meView{Subject: c.Subject, Permissions: perms, ExpiresAt: c.ExpiresAt, Settings: settingsView{
		ApprovalThreshold: s.Policy.Adjust.ApprovalThreshold,
		MaxAmount:         adjust.MaxAmount,
		MinReasonLen:      audit.MinReasonLen,
		PointValueLAK:     s.Policy.Report.PointValueLAK,
		LockDays:          int(s.Policy.Earn.PostLock / (24 * time.Hour)),
	}}, "Staff session")
}

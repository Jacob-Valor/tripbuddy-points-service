// Package adminapi is the staff API behind the points dashboard (cmd/admin): adjustments, kill
// switches, wallet lookup and alerts. Every route needs a backend staff token (EdDSA, aud
// points-dashboard) with the route's bp.* permission; the actor is always the token's subject.
package adminapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/adjust"
	"github.com/paperplanehq/tripbuddy-points-service/internal/audit"
	"github.com/paperplanehq/tripbuddy-points-service/internal/killswitch"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/monitor"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/authn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
	"github.com/paperplanehq/tripbuddy-points-service/internal/report"
)

// Audience is the aud a staff token must carry for this API.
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

type Deps struct {
	Tokens       Tokens
	Adjustments  Adjustments
	Wallets      Wallets
	KillSwitches KillSwitches
	Alerts       Alerts
	Reports      Reports
	Ping         func(ctx context.Context) error
	Log          *slog.Logger
}

type server struct{ Deps }

// MaxBody caps staff request bodies; every body here is a few fields.
const MaxBody = 16 << 10

func NewRouter(d Deps) http.Handler {
	s := &server{d}
	r := chi.NewRouter()
	r.Use(httpx.WithRequestID, httpx.LogRequests(d.Log), httpx.RecoverPanics(d.Log))
	r.NotFound(httpx.NotFound)
	r.MethodNotAllowed(httpx.MethodNotAllowed)
	r.Get("/healthz", s.healthz)

	r.Route("/api/v1/admin", func(r chi.Router) {
		r.Use(s.requireStaff)
		r.With(need(PermRead)).Get("/me", s.me)
		r.With(need(PermRead)).Get("/adjustments", s.listAdjustments)
		r.With(need(PermRead)).Get("/adjustments/{id}", s.getAdjustment)
		r.With(need(PermAdjust)).Post("/adjustments", s.createAdjustment)
		r.With(need(PermApprove)).Post("/adjustments/{id}/approve", s.approveAdjustment)
		r.With(need(PermApprove)).Post("/adjustments/{id}/reject", s.rejectAdjustment)
		r.With(need(PermRead)).Get("/kill-switches", s.listKillSwitches)
		r.With(need(PermKillSwitch)).Put("/kill-switches/{key}", s.putKillSwitch)
		r.With(need(PermRead)).Get("/wallets/{userID}", s.getWallet)
		r.With(need(PermRead)).Get("/alerts", s.listAlerts)
		r.With(need(PermReport)).Get("/reports", s.listReports)
		r.With(need(PermReport)).Get("/reports/{month}.csv", s.downloadReport)
	})
	return r
}

func (s *server) healthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.Ping(ctx); err != nil {
		s.Log.WarnContext(r.Context(), "healthz: database ping failed", slog.Any("error", err))
		httpx.WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable"})
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

type claimsKey struct{}

func claims(r *http.Request) authn.Claims {
	c, _ := r.Context().Value(claimsKey{}).(authn.Claims)
	return c
}

var (
	errUnauthenticated = httpx.NewError(http.StatusUnauthorized, "AUTHENTICATION_ERROR", "Could not validate credentials")
	errForbidden       = httpx.NewError(http.StatusForbidden, "FORBIDDEN", "You do not have permission for this action")
	errReason          = httpx.NewError(http.StatusUnprocessableEntity, "REASON_REQUIRED", "A reason of at least 5 characters is required")
	errBusy            = httpx.NewError(http.StatusServiceUnavailable, "SERVICE_BUSY", "The ledger is busy; retry the request")
)

// requireStaff accepts only staff tokens issued for this dashboard; app user tokens and other
// services' staff tokens are refused.
func (s *server) requireStaff(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || raw == "" {
			httpx.WriteError(w, r, errUnauthenticated)
			return
		}
		c, err := s.Tokens.Verify(r.Context(), raw)
		if err != nil || !c.HasAudience(Audience) {
			httpx.WriteError(w, r, errUnauthenticated)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), claimsKey{}, c)))
	})
}

func need(perm string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !claims(r).Has(perm) {
				httpx.WriteError(w, r, errForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (s *server) me(w http.ResponseWriter, r *http.Request) {
	c := claims(r)
	perms := c.Permissions
	if perms == nil {
		perms = []string{}
	}
	httpx.WriteSuccess(w, r, http.StatusOK, map[string]any{"subject": c.Subject, "permissions": perms, "expires_at": c.ExpiresAt}, "Staff session")
}

// writeError maps domain errors: adjust codes to their HTTP meaning, other business errors to 422,
// busy ledgers to 503; anything else is a logged 500.
func (s *server) writeError(w http.ResponseWriter, r *http.Request, err error) {
	if ae, ok := adjust.IsError(err); ok {
		status := http.StatusUnprocessableEntity
		switch ae.Code {
		case "NOT_FOUND":
			status = http.StatusNotFound
		case "SAME_APPROVER":
			status = http.StatusForbidden
		case "ALREADY_DECIDED":
			status = http.StatusConflict
		}
		httpx.WriteError(w, r, httpx.NewError(status, ae.Code, ae.Message))
		return
	}
	if le, ok := ledger.IsBusinessError(err); ok {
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
	s.Log.ErrorContext(r.Context(), "staff request failed", slog.Any("error", err), slog.String("request_id", httpx.RequestID(r.Context())))
	httpx.WriteError(w, r, err)
}

// validReason matches the audit_log rule, so a request the API accepts is never refused by the audit write.
func validReason(s string) bool { return len([]rune(strings.TrimSpace(s))) >= audit.MinReasonLen }

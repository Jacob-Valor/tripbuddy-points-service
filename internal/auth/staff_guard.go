package auth

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
)

// StaffAudience is the aud a staff token must carry to use the points dashboard.
const StaffAudience = "points-dashboard"

// Permissions carried in the staff token's bp claim.
const (
	PermRead       = "bp.read"
	PermAdjust     = "bp.adjust"
	PermApprove    = "bp.approve"
	PermKillSwitch = "bp.kill_switch"
	PermReport     = "bp.report"
	PermPayout     = "bp.payout" // creator payout batches (intent 0043)
	// PermBan only tells the dashboard to show ban / unban, which call tripbuddy-backend (intent
	// 0059); no staff route here accepts it, and the backend allows only its super-admin role.
	PermBan = "bp.ban"
)

var (
	errForbidden   = apperr.New(apperr.Forbidden, "FORBIDDEN", "You do not have permission for this action")
	errMFARequired = apperr.New(apperr.Forbidden, "MFA_REQUIRED", "Sign in with your authenticator code to use the dashboard")
	errStepUp      = apperr.New(apperr.Forbidden, "STEP_UP_REQUIRED", "Confirm with your authenticator code and try again")
)

// StaffGuard checks backend staff tokens (EdDSA, aud points-dashboard) for the staff API.
type StaffGuard struct {
	Tokens Tokens
	// RequireTOTP refuses every staff token whose amr lacks totp (STAFF_REQUIRE_TOTP, T36).
	RequireTOTP bool
	// StepUpMaxAge is the oldest auth_time accepted for a step-up action (STEP_UP_MAX_AGE, ID13).
	StepUpMaxAge time.Duration
	Now          func() time.Time // the clock auth_time is measured against
	Log          *slog.Logger
}

type staffKey struct{}

// Staff is the staff token Require let through; the actor of every staff action is its Subject.
func Staff(ctx context.Context) Claims {
	c, _ := ctx.Value(staffKey{}).(Claims)
	return c
}

// Require accepts only staff tokens issued for this dashboard, with a session id (ID7); app user
// tokens and other services' staff tokens are refused. With RequireTOTP, a token signed in without
// TOTP is refused too (T36), even though identity should never have issued it.
func (g *StaffGuard) Require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, ok := bearer(r)
		if !ok {
			httpx.WriteError(w, r, httpx.ErrUnauthenticated)
			return
		}
		c, err := g.Tokens.Verify(r.Context(), raw)
		if err != nil || !c.HasAudience(StaffAudience) || c.SessionID == "" {
			httpx.WriteError(w, r, httpx.ErrUnauthenticated)
			return
		}
		if g.RequireTOTP && !c.HasAMR("totp") {
			httpx.Fail(w, r, g.Log, errMFARequired)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), staffKey{}, c)))
	})
}

// FreshAuth is the step-up rule (ID13): the person proved who they are at most StepUpMaxAge ago.
// A token without auth_time never passes, and neither does one more than Leeway in the future: a
// skewed or wrong identity clock would otherwise count as fresh until that time arrives.
func (g *StaffGuard) FreshAuth(r *http.Request) error {
	at := Staff(r.Context()).AuthTime
	age := g.Now().Sub(at)
	if at.IsZero() || age > g.StepUpMaxAge || age < -Leeway {
		return errStepUp
	}
	return nil
}

// StepUp guards a route whose every call needs FreshAuth (approve, reject).
func (g *StaffGuard) StepUp(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := g.FreshAuth(r); err != nil {
			httpx.Fail(w, r, g.Log, err)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Need refuses a staff token without the permission perm.
func (g *StaffGuard) Need(perm string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !Staff(r.Context()).Has(perm) {
				httpx.Fail(w, r, g.Log, errForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// Package staff mounts the staff API behind the points dashboard (cmd/admin): each module's staff
// handlers behind auth.StaffGuard. Every route needs a backend staff token (EdDSA, aud
// points-dashboard) with the route's bp.* permission; the actor is always the token's subject, and
// each subject has its own read and write budget (Limits). /me is served here: it reports the
// policy of several modules at once.
package staff

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/adjust"
	adjusthttp "github.com/paperplanehq/tripbuddy-points-service/internal/adjust/handler"
	"github.com/paperplanehq/tripbuddy-points-service/internal/audit"
	"github.com/paperplanehq/tripbuddy-points-service/internal/auth"
	creatorhttp "github.com/paperplanehq/tripbuddy-points-service/internal/creator/handler"
	creatorcashhttp "github.com/paperplanehq/tripbuddy-points-service/internal/creatorcash/handler"
	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/issue"
	issuehttp "github.com/paperplanehq/tripbuddy-points-service/internal/issue/handler"
	killswitchhttp "github.com/paperplanehq/tripbuddy-points-service/internal/killswitch/handler"
	ledgerhttp "github.com/paperplanehq/tripbuddy-points-service/internal/ledger/handler"
	monitorhttp "github.com/paperplanehq/tripbuddy-points-service/internal/monitor/handler"
	"github.com/paperplanehq/tripbuddy-points-service/internal/payable"
	payablehttp "github.com/paperplanehq/tripbuddy-points-service/internal/payable/handler"
	"github.com/paperplanehq/tripbuddy-points-service/internal/payout"
	payouthttp "github.com/paperplanehq/tripbuddy-points-service/internal/payout/handler"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/ratelimit"
	"github.com/paperplanehq/tripbuddy-points-service/internal/report"
	reporthttp "github.com/paperplanehq/tripbuddy-points-service/internal/report/handler"
	reviewhttp "github.com/paperplanehq/tripbuddy-points-service/internal/review/handler"
)

// Policy is the settings the services behind Deps were built with; cmd/admin passes the same values
// to both, and /me tells the dashboard exactly these.
type Policy struct {
	Adjust adjust.Settings
	Earn   earn.Settings // what the ledger runs with
	Report report.Settings
	Payout payout.Settings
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
	Tokens       auth.Tokens
	Staff        StaffAuth
	Now          func() time.Time // the clock auth_time is measured against
	Adjustments  adjusthttp.Adjustments
	Refusals     adjusthttp.Refusals
	VoucherDesk  ledgerhttp.VoucherDesk
	Issues       issuehttp.Issues
	Policy       Policy
	Wallets      ledgerhttp.Wallets
	TestGroups   ledgerhttp.TestGroups
	UserStatuses ledgerhttp.UserStatuses
	KillSwitches killswitchhttp.Switches
	Alerts       monitorhttp.Alerts
	Reports      reporthttp.Reports // stored runs; cmd/report makes them, this API never does
	Statements   reporthttp.Statements
	Creators     creatorhttp.Creators
	Reviews      reviewhttp.Reviews
	Farming      reporthttp.Farming
	Payables     payablehttp.Payables // vendor payable (intent 0026)
	CreatorCash  creatorcashhttp.Months
	Guarantees   creatorcashhttp.Guarantees // Founding Creator guarantee (intent 0044)
	Payouts      payouthttp.Payouts         // creator payout batches (intent 0043)
	Limits       Limits
	Ping         func(ctx context.Context) error
	Log          *slog.Logger
}

func NewRouter(d Deps) http.Handler {
	g := &auth.StaffGuard{Tokens: d.Tokens, RequireTOTP: d.Staff.RequireTOTP, StepUpMaxAge: d.Staff.StepUpMaxAge, Now: d.Now, Log: d.Log}
	l := limiter{writes: ratelimit.New(d.Limits.Writes, d.Now), reads: ratelimit.New(d.Limits.Reads, d.Now), log: d.Log}
	adjustments := adjusthttp.Staff{Adjustments: d.Adjustments, Log: d.Log}
	issues := issuehttp.Staff{Issues: d.Issues, Log: d.Log}
	switches := killswitchhttp.Staff{Switches: d.KillSwitches, Guard: g, Log: d.Log}
	wallets := ledgerhttp.Staff{Wallets: d.Wallets, Log: d.Log}
	userStatus := ledgerhttp.StaffUserStatus{Statuses: d.UserStatuses, Log: d.Log}
	testGroup := ledgerhttp.StaffTestGroup{TestGroups: d.TestGroups, Guard: g, Log: d.Log}
	refunds := adjusthttp.RefusalRoutes{Refusals: d.Refusals, Log: d.Log}
	vouchers := ledgerhttp.StaffVouchers{Desk: d.VoucherDesk, Log: d.Log}
	alerts := monitorhttp.Staff{Alerts: d.Alerts, Log: d.Log}
	creators := creatorhttp.Staff{Creators: d.Creators, Log: d.Log}
	reports := reporthttp.Staff{Reports: d.Reports, Statements: d.Statements, Farming: d.Farming, Log: d.Log}
	reviews := reviewhttp.Staff{Reviews: d.Reviews, Log: d.Log}
	payables := payablehttp.Staff{Payables: d.Payables, Log: d.Log}
	cash := creatorcashhttp.Staff{Months: d.CreatorCash, Log: d.Log}
	guarantees := creatorcashhttp.GuaranteeStaff{Guarantees: d.Guarantees, Log: d.Log}
	payouts := payouthttp.Staff{Payouts: d.Payouts, Guard: g, Log: d.Log}

	r := chi.NewRouter()
	r.Use(httpx.WithRequestID, httpx.LogRequests(d.Log), httpx.RecoverPanics(d.Log))
	r.NotFound(httpx.NotFound)
	r.MethodNotAllowed(httpx.MethodNotAllowed)
	r.Get("/healthz", httpx.Healthz(d.Log, d.Ping))

	r.Route("/api/v1/admin", func(r chi.Router) {
		r.Use(g.Require, l.limit)
		r.With(g.Need(auth.PermRead)).Get("/me", me(d.Policy))
		r.With(g.Need(auth.PermRead)).Get("/adjustments", adjustments.List)
		r.With(g.Need(auth.PermRead)).Get("/adjustments/{id}", adjustments.Get)
		r.With(g.Need(auth.PermAdjust)).Post("/adjustments", adjustments.Create)
		r.With(g.Need(auth.PermApprove), g.StepUp).Post("/adjustments/{id}/approve", adjustments.Approve)
		r.With(g.Need(auth.PermApprove), g.StepUp).Post("/adjustments/{id}/reject", adjustments.Reject)
		r.With(g.Need(auth.PermRead)).Get("/creator-disputes", adjustments.Disputes)
		r.With(g.Need(auth.PermRead)).Get("/creator-disputes/{id}", adjustments.Dispute)
		r.With(g.Need(auth.PermAdjust)).Post("/creator-disputes", adjustments.OpenDispute)
		r.With(g.Need(auth.PermAdjust)).Post("/creator-disputes/{id}/answered", adjustments.AnswerDispute)
		r.With(g.Need(auth.PermAdjust)).Post("/creator-disputes/{id}/no-change", adjustments.NoChange)
		r.With(g.Need(auth.PermRead)).Get("/issues", issues.List)
		r.With(g.Need(auth.PermRead)).Get("/issues/{id}", issues.Get)
		r.With(g.Need(auth.PermAdjust)).Post("/issues", issues.Create)
		r.With(g.Need(auth.PermApprove), g.StepUp).Post("/issues/{id}/approve", issues.Approve)
		r.With(g.Need(auth.PermApprove), g.StepUp).Post("/issues/{id}/reject", issues.Reject)
		r.With(g.Need(auth.PermRead)).Get("/accounts", issues.Accounts)
		r.With(g.Need(auth.PermRead)).Get("/accounts/{id}", issues.Account)
		r.With(g.Need(auth.PermRead)).Get("/campaigns", issues.Campaigns)
		r.With(g.Need(auth.PermRead)).Get("/campaigns/{id}", issues.Campaign)
		r.With(g.Need(auth.PermAdjust)).Post("/campaigns", issues.CreateCampaign)
		r.With(g.Need(auth.PermAdjust)).Post("/campaigns/{id}/end", issues.EndCampaign)
		r.With(g.Need(auth.PermRead)).Get("/kill-switches", switches.List)
		r.With(g.Need(auth.PermKillSwitch)).Put("/kill-switches/{key}", switches.Put)
		r.With(g.Need(auth.PermRead)).Get("/wallets/{userID}", wallets.GetWallet)
		r.With(g.Need(auth.PermRead)).Get("/users/{userID}/status", userStatus.Get)
		r.With(g.Need(auth.PermRead)).Get("/vouchers", vouchers.List)
		r.With(g.Need(auth.PermRead)).Get("/vouchers/{id}", vouchers.Get)
		r.With(g.Need(auth.PermRead)).Get("/vouchers/by-code/{code}", vouchers.GetByCode)
		r.With(g.Need(auth.PermRead)).Get("/rewards", vouchers.Rewards)
		r.With(g.Need(auth.PermRead)).Get("/vendors/{vendorID}/staff", vouchers.VendorStaff)
		r.With(g.Need(auth.PermRead)).Get("/voucher-refunds", refunds.List)
		r.With(g.Need(auth.PermRead)).Get("/voucher-refunds/{id}", refunds.Get)
		r.With(g.Need(auth.PermAdjust)).Post("/voucher-refunds", refunds.Create)
		r.With(g.Need(auth.PermApprove), g.StepUp).Post("/voucher-refunds/{id}/approve", refunds.Approve)
		r.With(g.Need(auth.PermApprove), g.StepUp).Post("/voucher-refunds/{id}/reject", refunds.Reject)
		r.With(g.Need(auth.PermRead)).Get("/alerts", alerts.List)
		r.With(g.Need(auth.PermReport)).Get("/reports", reports.List)
		r.With(g.Need(auth.PermReport)).Get("/reports/farming", reports.FarmingReport)
		r.With(g.Need(auth.PermReport)).Get("/reports/{month}.csv", reports.Download)
		r.With(g.Need(auth.PermReport)).Get("/sponsors/{id}/statement", reports.SponsorStatement)
		r.With(g.Need(auth.PermRead)).Get("/creators", creators.List)
		r.With(g.Need(auth.PermRead)).Get("/creators/{user_id}", creators.Get)
		// Review queue (intent 0050): moderators decide with bp.adjust (the docs name no moderator
		// permission) and a fresh sign-in, as every other staff approve and reject (spec.md).
		r.With(g.Need(auth.PermRead)).Get("/reviews", reviews.List)
		r.With(g.Need(auth.PermRead)).Get("/reviews/{id}", reviews.Get)
		r.With(g.Need(auth.PermAdjust), g.StepUp).Post("/reviews/{id}/approve", reviews.Approve)
		r.With(g.Need(auth.PermAdjust), g.StepUp).Post("/reviews/{id}/reject", reviews.Reject)
		r.With(g.Need(auth.PermReport)).Get("/test-group", testGroup.Get)
		r.With(g.Need(auth.PermKillSwitch)).Put("/test-group", testGroup.Put)
		r.With(g.Need(auth.PermRead)).Get("/vendors", payables.Vendors)
		r.With(g.Need(auth.PermRead)).Get("/vendors/{id}/statement", payables.Statement)
		r.With(g.Need(auth.PermReport)).Get("/vendors/{id}/statement.csv", payables.StatementCSV)
		r.With(g.Need(auth.PermRead)).Get("/vendor-payments", payables.Payments)
		r.With(g.Need(auth.PermRead)).Get("/vendor-payments/{id}", payables.Payment)
		r.With(g.Need(auth.PermAdjust)).Post("/vendor-payments", payables.CreatePayment)
		r.With(g.Need(auth.PermApprove), g.StepUp).Post("/vendor-payments/{id}/approve", payables.ApprovePayment)
		r.With(g.Need(auth.PermApprove), g.StepUp).Post("/vendor-payments/{id}/reject", payables.RejectPayment)
		r.With(g.Need(auth.PermRead)).Get("/vendor-disputes", payables.Disputes)
		r.With(g.Need(auth.PermAdjust)).Post("/vendor-disputes", payables.OpenDispute)
		r.With(g.Need(auth.PermAdjust)).Post("/vendor-disputes/{id}/close", payables.CloseDispute)
		r.With(g.Need(auth.PermReport)).Get("/creator-cash/closes", cash.Closes)
		r.With(g.Need(auth.PermReport)).Get("/creator-cash/closes/{month}", cash.Close)
		r.With(g.Need(auth.PermRead)).Get("/creator-cash/creators/{user_id}", cash.Creator)
		r.With(g.Need(auth.PermReport)).Get("/creator-cash/holds", cash.Holds)
		// Founding Creator guarantee (intent 0044): one approver with bp.approve and a fresh sign-in;
		// the payout batch is the second gate before any transfer.
		r.With(g.Need(auth.PermRead)).Get("/guarantee/creators", guarantees.Creators)
		r.With(g.Need(auth.PermRead)).Get("/guarantee/{month}", guarantees.Month)
		r.With(g.Need(auth.PermApprove), g.StepUp).Post("/guarantee/{month}/lines/{user_id}/approve", guarantees.Approve)
		r.With(g.Need(auth.PermApprove), g.StepUp).Post("/guarantee/{month}/lines/{user_id}/exclude", guarantees.Exclude)
		// Creator payout (intent 0043): bp.payout on every route; the decision also needs bp.approve
		// and a fresh sign-in, so a payout clerk cannot approve and a points approver cannot release cash.
		r.With(g.Need(auth.PermPayout)).Get("/payouts/candidates", payouts.Candidates)
		r.With(g.Need(auth.PermPayout)).Get("/payouts", payouts.List)
		r.With(g.Need(auth.PermPayout)).Post("/payouts", payouts.Build)
		r.With(g.Need(auth.PermPayout)).Get("/payouts/{id}", payouts.Get)
		r.With(g.Need(auth.PermPayout), g.Need(auth.PermApprove), g.StepUp).Post("/payouts/{id}/approve", payouts.Approve)
		r.With(g.Need(auth.PermPayout), g.Need(auth.PermApprove), g.StepUp).Post("/payouts/{id}/reject", payouts.Reject)
		// The file holds bank account numbers: a fresh sign-in for every download.
		r.With(g.Need(auth.PermPayout), g.StepUp).Get("/payouts/{id}/export.csv", payouts.Export)
		r.With(g.Need(auth.PermPayout)).Post("/payouts/{id}/lines/{user_id}/paid", payouts.Paid)
		r.With(g.Need(auth.PermPayout)).Post("/payouts/{id}/lines/{user_id}/failed", payouts.Failed)
		// Holds move no money (spec req. 13): one person with bp.payout, no fresh sign-in.
		r.With(g.Need(auth.PermPayout)).Get("/payouts/holds", payouts.Holds)
		r.With(g.Need(auth.PermPayout)).Post("/payouts/holds", payouts.PlaceHold)
		r.With(g.Need(auth.PermPayout)).Post("/payouts/holds/{id}/release", payouts.ReleaseHold)
	})
	return r
}

type limiter struct {
	writes, reads *ratelimit.Limiter
	log           *slog.Logger
}

// limit spends one token of the caller's read or write budget; it runs after the staff guard, so
// the key is a verified subject. A request refused for permission or step-up still spends its token.
func (l limiter) limit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lim, budget := l.writes, "write"
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			lim, budget = l.reads, "read"
		}
		sub := auth.Staff(r.Context()).Subject
		if ok, wait := lim.Allow(sub); !ok {
			l.log.WarnContext(r.Context(), "staff rate limited", slog.String("staff", sub), slog.String("budget", budget),
				slog.Duration("retry_after", wait), slog.String("request_id", httpx.RequestID(r.Context())))
			httpx.TooManyRequests(w, r, wait)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// settingsView is the policy the dashboard shows staff before the server enforces it. Each value is
// the one the services run with (Deps.Policy), or the adjust and audit constants.
type settingsView struct {
	ApprovalThreshold   int   `json:"approval_threshold"`
	MaxAmount           int   `json:"max_amount"`
	MinReasonLen        int   `json:"min_reason_len"`
	PointValueLAK       int64 `json:"point_value_lak"`
	LockDays            int   `json:"lock_days"`
	ApprovalExpiryHours int   `json:"approval_expiry_hours"`
	// The issue log's constants (intent 0038): request cap, sponsor price, campaign quota cap.
	IssueMaxAmount             int `json:"issue_max_amount"`
	SponsorPointLAK            int `json:"sponsor_point_lak"`
	CampaignMaxQuotaPerUserDay int `json:"campaign_max_quota_per_user_day"`
	IssueExpiryHours           int `json:"issue_expiry_hours"`
	// The vendor statement calendar (Spec §5.2, intent 0026): Lao days of the next month.
	VendorStatementReadyDay  int `json:"vendor_statement_ready_day"`
	VendorDisputesByDay      int `json:"vendor_disputes_by_day"`
	VendorPayByDay           int `json:"vendor_pay_by_day"`
	VendorPaymentExpiryHours int `json:"vendor_payment_expiry_hours"`
	// The creator cash request cap in LAK (intent 0045).
	CreatorMaxAmountLAK int `json:"creator_max_amount_lak"`
	// Creator payout (intent 0043).
	PayoutMinimumLAK         int64 `json:"payout_minimum_lak"`
	PayoutDeletionMinimumLAK int64 `json:"payout_deletion_minimum_lak"`
	PayoutCarryMonths        int   `json:"payout_carry_months"`
	PayoutBuildDay           int   `json:"payout_build_day"`
	PayoutBatchExpiryHours   int   `json:"payout_batch_expiry_hours"`
}

type meView struct {
	Subject     string       `json:"subject"`
	Permissions []string     `json:"permissions"`
	ExpiresAt   time.Time    `json:"expires_at"`
	Settings    settingsView `json:"settings"`
}

func me(p Policy) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c := auth.Staff(r.Context())
		perms := c.Permissions
		if perms == nil {
			perms = []string{}
		}
		httpx.WriteSuccess(w, r, http.StatusOK, meView{Subject: c.Subject, Permissions: perms, ExpiresAt: c.ExpiresAt, Settings: settingsView{
			ApprovalThreshold:          p.Adjust.ApprovalThreshold,
			MaxAmount:                  adjust.MaxAmount,
			MinReasonLen:               audit.MinReasonLen,
			PointValueLAK:              p.Report.PointValueLAK,
			LockDays:                   int(p.Earn.PostLock / (24 * time.Hour)),
			ApprovalExpiryHours:        int(adjust.RequestTTL / time.Hour),
			IssueMaxAmount:             issue.MaxAmount,
			SponsorPointLAK:            issue.LAKPerSponsorPoint,
			CampaignMaxQuotaPerUserDay: issue.MaxQuotaPerUserDay,
			IssueExpiryHours:           int(issue.RequestTTL / time.Hour),
			VendorStatementReadyDay:    payable.ReadyDay,
			VendorDisputesByDay:        payable.DisputesDay,
			VendorPayByDay:             payable.PayByDay,
			VendorPaymentExpiryHours:   int(payable.RequestTTL / time.Hour),
			CreatorMaxAmountLAK:        adjust.MaxCreatorAmount,
			PayoutMinimumLAK:           p.Payout.MinimumLAK,
			PayoutDeletionMinimumLAK:   p.Payout.DeletionMinimumLAK,
			PayoutCarryMonths:          p.Payout.CarryMonths,
			PayoutBuildDay:             p.Payout.BuildDay,
			PayoutBatchExpiryHours:     int(payout.BatchTTL / time.Hour),
		}}, "Staff session")
	}
}

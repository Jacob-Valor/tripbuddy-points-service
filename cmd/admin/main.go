// Command admin serves the staff API behind the points dashboard, as points_admin.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paperplanehq/tripbuddy-points-service/internal/adjust"
	adjustpg "github.com/paperplanehq/tripbuddy-points-service/internal/adjust/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/auth"
	"github.com/paperplanehq/tripbuddy-points-service/internal/clients/identity"
	"github.com/paperplanehq/tripbuddy-points-service/internal/creator"
	creatorpg "github.com/paperplanehq/tripbuddy-points-service/internal/creator/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/creatorcash"
	creatorcashpg "github.com/paperplanehq/tripbuddy-points-service/internal/creatorcash/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/issue"
	issuepg "github.com/paperplanehq/tripbuddy-points-service/internal/issue/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/killswitch"
	killswitchpg "github.com/paperplanehq/tripbuddy-points-service/internal/killswitch/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	ledgerpg "github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo"
	monitorpg "github.com/paperplanehq/tripbuddy-points-service/internal/monitor/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/payable"
	payablepg "github.com/paperplanehq/tripbuddy-points-service/internal/payable/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/payout"
	payoutpg "github.com/paperplanehq/tripbuddy-points-service/internal/payout/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/config"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/ratelimit"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/serve"
	"github.com/paperplanehq/tripbuddy-points-service/internal/report"
	reportpg "github.com/paperplanehq/tripbuddy-points-service/internal/report/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/review"
	reviewpg "github.com/paperplanehq/tripbuddy-points-service/internal/review/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/server/staff"
)

func main() {
	cfg, err := config.LoadAdmin()
	if err != nil {
		slog.Error("admin did not start", slog.Any("error", err))
		os.Exit(1)
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	slog.SetDefault(log)

	ctx, stop := serve.Context()
	err = run(ctx, cfg, log)
	stop()
	if err != nil {
		log.Error("admin stopped", slog.Any("error", err))
		os.Exit(1)
	}
}

// newServer connects as points_admin and wires the staff API; the caller closes the pool.
func newServer(ctx context.Context, cfg config.Admin, log *slog.Logger) (*http.Server, *pgxpool.Pool, error) {
	// The one rates check (intent 0042 req. 11): the staff views cap estimates with these rates.
	rates, err := creatorcash.NewRates(creatorcash.RateSettings(cfg.CreatorRates))
	if err != nil {
		return nil, nil, fmt.Errorf("config: %w", err)
	}
	pool, err := pgutil.Connect(ctx, cfg.DatabaseURL, pgutil.API(cfg.DBMaxConns))
	if err != nil {
		return nil, nil, err
	}

	repo := killswitchpg.New(pool)
	switches := killswitch.NewService(repo, nil)
	earnSettings := earn.Default
	led := ledger.NewService(ledgerpg.New(pool), repo, earnSettings, nil)
	settings := adjust.Settings{ApprovalThreshold: cfg.ApprovalThreshold}
	adjRepo := adjustpg.New(pool, led)
	adj := adjust.NewService(adjRepo, settings, nil)
	limits := staff.Limits{
		Writes: ratelimit.Rule{PerMinute: cfg.StaffWritesPerMinute, Burst: cfg.StaffWriteBurst},
		Reads:  ratelimit.Rule{PerMinute: cfg.StaffReadsPerMinute, Burst: cfg.StaffReadsPerMinute},
	}
	grace := time.Duration(cfg.DeletionGraceDays) * 24 * time.Hour
	payoutSettings := payout.Settings{MinimumLAK: cfg.Payout.MinimumLAK, DeletionMinimumLAK: cfg.Payout.DeletionMinimumLAK,
		CarryMonths: cfg.Payout.CarryMonths, BuildDay: cfg.Payout.BuildDay, LaunchDay: cfg.CreatorLaunchDay, DeletionGrace: grace, Loc: earn.Lao}
	sign := func(r *http.Request, body []byte) { auth.SignRequest(r, cfg.Payout.IdentitySecret, time.Now(), body) }
	accounts := payoutAccounts{identity.New(cfg.Payout.IdentityURL, sign, nil)}
	handler := staff.NewRouter(staff.Deps{
		Tokens:       auth.NewKeySet(cfg.JWKSURL, cfg.JWKS.Issuer, cfg.JWKS.StaleIfError, log),
		Staff:        staff.StaffAuth{RequireTOTP: cfg.StaffRequireTOTP, StepUpMaxAge: cfg.StepUpMaxAge},
		Now:          time.Now,
		Adjustments:  adj,
		Refusals:     adjust.NewRefusals(adjRepo, nil),
		VoucherDesk:  ledger.NewVoucherDesk(ledgerpg.New(pool)),
		Issues:       issue.NewService(issuepg.New(pool), nil),
		Policy:       staff.Policy{Adjust: settings, Earn: earnSettings, Report: report.Default, Payout: payoutSettings},
		Wallets:      led,
		TestGroups:   ledger.NewTestGroups(ledgerpg.New(pool), earnSettings.TestGroup),
		UserStatuses: ledger.NewUserStatuses(ledgerpg.New(pool), earnSettings.TestGroup, grace, nil),
		KillSwitches: switches,
		Alerts:       monitorpg.New(pool),
		Reports:      reportpg.New(pool),
		Statements:   report.NewStatements(reportpg.New(pool), nil),
		Creators:     creator.NewStaff(creatorpg.New(pool), earn.Lao, nil),
		Reviews:      review.NewService(led, reviewpg.New(pool, led), nil),
		Farming:      report.NewFarming(reportpg.New(pool), report.FarmingDefault, nil),
		Payables:     payable.NewService(payablepg.New(pool), repo, nil),
		CreatorCash:  creatorcash.NewMonths(creatorcashpg.New(pool), rates),
		Guarantees:   creatorcash.NewGuaranteeReview(creatorcashpg.NewGuaranteeReview(pool), repo, nil),
		Payouts:      payout.NewService(payoutpg.New(pool), accounts, repo, payoutSettings, nil),
		Limits:       limits,
		Ping:         pool.Ping,
		Log:          log,
	})
	return serve.Server(cfg.Port, handler), pool, nil
}

// payoutAccounts is identity's payout-account lookup as the payout builder reads it.
type payoutAccounts struct{ c *identity.Client }

func (a payoutAccounts) PayoutAccount(ctx context.Context, userID string) (payout.Account, bool, error) {
	got, ok, err := a.c.PayoutAccount(ctx, userID)
	return payout.Account{Bank: got.Bank, AccountName: got.AccountName, AccountNumber: got.AccountNumber}, ok, err
}

func run(ctx context.Context, cfg config.Admin, log *slog.Logger) error {
	srv, pool, err := newServer(ctx, cfg, log)
	if err != nil {
		return err
	}
	defer pool.Close()
	return serve.Run(ctx, log, srv, cfg.ShutdownTimeout)
}

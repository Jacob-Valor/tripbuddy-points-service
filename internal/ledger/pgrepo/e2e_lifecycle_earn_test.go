package pgrepo_test

import (
	"context"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paperplanehq/tripbuddy-points-service/internal/auth"
	"github.com/paperplanehq/tripbuddy-points-service/internal/auth/pgnonces"
	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/killswitch"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/server/public"
)

// Reviews and app opens of a refused user through the real router as points_app: the refusal is
// stored (migration 00059 widened the CHECKs) and answered, never a 500.

// refuseUnknownRouter is router() with EARN_AGE_UNKNOWN=refuse (the Spec §3.3 rule).
func refuseUnknownRouter(p *pgxpool.Pool) http.Handler {
	ks := switches(p)
	s := earn.Default
	s.RefuseUnknownAge = true
	return public.NewRouter(public.Deps{
		Ledger:       ledger.NewService(pgrepo.New(p), ks, s, nil),
		KillSwitches: killswitch.NewService(ks, nil),
		Ping:         p.Ping,
		Log:          slog.New(slog.DiscardHandler),
		Tokens:       auth.HS256(e2eJWTSecret),
		EventsSecret: e2eEventsSecret,
		AdminSecret:  e2eAdminSecret,
		Nonces:       pgnonces.New(p),
	})
}

// TestHTTPReviewAgeUnknown: a review from a user with no known age answers age_unknown (200), the
// reviews row is stored refused with that outcome, nothing is paid.
func TestHTTPReviewAgeUnknown(t *testing.T) {
	requireDB(t)
	ruleOn(t, earn.RuleReview)
	h := refuseUnknownRouter(appPool(t))
	u := user(t)
	id := reviewID(u, false)
	res := eventResult(t, h, signedReview(u+":r1", time.Now().Add(-time.Minute), fullReviewData(u, id, "pl-"+id, "")))
	if res.Outcome != earn.OutcomeAgeUnknown || res.Amount != 0 || res.EntryID != nil {
		t.Fatalf("review = %+v", res)
	}
	var status, outcome string
	if err := pool.QueryRow(context.Background(), `SELECT status, outcome FROM reviews WHERE review_id = $1`, id).Scan(&status, &outcome); err != nil ||
		status != ledger.ReviewRefused || outcome != earn.OutcomeAgeUnknown {
		t.Errorf("reviews row %s %s %v", status, outcome, err)
	}
	if res := eventResult(t, h, signedReview(u+":r2", time.Now().Add(-time.Minute), fullReviewData(u, id, "pl-"+id, ""))); res.Outcome != earn.OutcomeAlreadyProcessed {
		t.Errorf("re-sent = %+v", res)
	}
}

// TestHTTPStreakAgeUnknown: an app open of a user with no known age answers age_unknown (200) and
// decides the Lao day as refused: no points, no streak day.
func TestHTTPStreakAgeUnknown(t *testing.T) {
	requireDB(t)
	ruleOn(t, earn.RuleStreak)
	h := refuseUnknownRouter(appPool(t))
	u := user(t)
	at := time.Now().Add(-time.Minute)
	res := eventResult(t, h, signedBody(u+":o1", openBody(u, u+":o1", 5, at)))
	if res.Outcome != earn.OutcomeAgeUnknown || res.Amount != 0 || res.StreakDay != 0 {
		t.Fatalf("open = %+v", res)
	}
	var kind, outcome string
	var points int
	if err := pool.QueryRow(context.Background(), `SELECT kind, outcome, points FROM streak_days WHERE user_id = $1`, u).Scan(&kind, &outcome, &points); err != nil ||
		kind != earn.StreakRefused || outcome != earn.OutcomeAgeUnknown || points != 0 {
		t.Errorf("streak_days row %s %s %d %v", kind, outcome, points, err)
	}
	var entries int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM point_entries WHERE user_id = $1`, u).Scan(&entries); err != nil || entries != 0 {
		t.Errorf("entries %d %v", entries, err)
	}
	if res := eventResult(t, h, signedBody(u+":o2", openBody(u, u+":o2", 5, at))); res.Outcome != earn.OutcomeAlreadyProcessed {
		t.Errorf("second open = %+v", res)
	}
}

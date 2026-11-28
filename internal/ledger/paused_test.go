package ledger_test

import (
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
)

func TestEarnPausedBySwitch(t *testing.T) {
	for _, key := range []string{"earn.rule.post", "earn.category.create"} {
		t.Run(key, func(t *testing.T) {
			repo := newMemRepo()
			switches := offSwitches{key: true}
			svc := ledger.NewService(repo, switches, earn.Default, func() time.Time { return written })

			res := mustHandle(t, svc, "e1", "p1", 20)
			if res.Outcome != earn.OutcomePaused || res.Amount != 0 || res.EntryID != nil {
				t.Fatalf("paused = %+v", res)
			}
			d := repo.decisions["u1|p1"]
			if d.Qualified || d.Outcome != earn.OutcomePaused || len(repo.entries) != 0 {
				t.Fatalf("decision %+v, entries %d", d, len(repo.entries))
			}
			// A duplicate delivery replays the stored paused result, even after the switch is back on.
			switches[key] = false
			if res := mustHandle(t, svc, "e1", "p1", 20); !res.Duplicate || res.Outcome != earn.OutcomePaused {
				t.Errorf("duplicate = %+v", res)
			}
			if res := mustHandle(t, svc, "e2", "p1", 20); res.Outcome != earn.OutcomeAlreadyProcessed || res.Amount != 0 {
				t.Errorf("paused post re-sent = %+v, want already_processed", res)
			}
			// The paused post used no bracket slot: the next three posts each earn 10.
			for i, post := range []string{"p2", "p3", "p4"} {
				if res := mustHandle(t, svc, "n"+post, post, 20); res.Amount != 10 {
					t.Errorf("post %d after switch on = %+v", i+2, res)
				}
			}
		})
	}
	t.Run("other switches do not pause posts", func(t *testing.T) {
		switches := offSwitches{"earn.category.daily": true, "earn.rule.visit": true, "redeem.all": true, "payout.all": true}
		svc := ledger.NewService(newMemRepo(), switches, earn.Default, func() time.Time { return written })
		if res := mustHandle(t, svc, "e1", "p1", 20); res.Outcome != earn.OutcomeAwarded {
			t.Errorf("result = %+v", res)
		}
	})
	t.Run("switch read fails before any write", func(t *testing.T) {
		repo := newMemRepo()
		svc := ledger.NewService(repo, offSwitches{failing: true}, earn.Default, func() time.Time { return written })
		if _, err := handle(t, svc, "e1", "p1", 20); err != errFail { //nolint:errorlint // the fake returns the sentinel itself
			t.Errorf("err = %v", err)
		}
		if len(repo.events) != 0 {
			t.Errorf("event written despite the failed switch read")
		}
	})
}

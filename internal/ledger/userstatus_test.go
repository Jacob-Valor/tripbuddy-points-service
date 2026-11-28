package ledger_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

func userEvent(eventID, typ, userID string, version int64) (ledger.Event, []byte) {
	data := fmt.Sprintf(`{"user_id":%q,"version":%d}`, userID, version)
	raw := fmt.Sprintf(`{"event_id":%q,"type":%q,"occurred_at":%q,"data":%s}`, eventID, typ, occurred.Format(time.RFC3339), data)
	return ledger.Event{EventID: eventID, Type: typ, OccurredAt: occurred, Data: []byte(data)}, []byte(raw)
}

func mustUserEvent(t *testing.T, svc *ledger.Service, eventID, typ string, version int64) ledger.EventResult {
	t.Helper()
	ev, raw := userEvent(eventID, typ, "u1", version)
	res, err := svc.HandleEvent(context.Background(), ev, raw)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// TestUserBanFreezesEarn: a banned author's post is decided as user_banned (no points, not
// qualified); a stale unban changes nothing; a newer unban lets later posts earn, and the refused
// post is never paid.
func TestUserBanFreezesEarn(t *testing.T) {
	repo := newMemRepo()
	svc := ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return written })

	if res := mustUserEvent(t, svc, "b1", ledger.EventUserBanned, 5); res.Outcome != ledger.OutcomeApplied || res.Amount != 0 {
		t.Fatalf("ban = %+v", res)
	}
	res := mustHandle(t, svc, "e1", "p1", 20)
	if res.Outcome != earn.OutcomeUserBanned || res.Amount != 0 || res.EntryID != nil {
		t.Fatalf("banned post = %+v", res)
	}
	if d := repo.decisions["u1|p1"]; d.Qualified || d.Outcome != earn.OutcomeUserBanned || len(repo.entries) != 0 {
		t.Fatalf("decision %+v, entries %d", d, len(repo.entries))
	}

	for _, v := range []int64{4, 5} {
		res := mustUserEvent(t, svc, fmt.Sprintf("old%d", v), ledger.EventUserUnbanned, v)
		if res.Outcome != ledger.OutcomeStaleVersion {
			t.Errorf("unban v%d after ban v5 = %+v, want stale_version", v, res)
		}
	}
	if s := repo.statuses["u1"]; !s.Banned || s.Version != 5 || s.EventID != "b1" {
		t.Fatalf("status after stale unbans = %+v", s)
	}
	if res := mustHandle(t, svc, "e2", "p2", 20); res.Outcome != earn.OutcomeUserBanned {
		t.Errorf("post after stale unban = %+v", res)
	}

	if res := mustUserEvent(t, svc, "u6", ledger.EventUserUnbanned, 6); res.Outcome != ledger.OutcomeApplied {
		t.Fatalf("unban v6 = %+v", res)
	}
	if res := mustHandle(t, svc, "e3", "p1", 20); res.Outcome != earn.OutcomeAlreadyProcessed || res.Amount != 0 {
		t.Errorf("refused post re-sent after unban = %+v, want already_processed", res)
	}
	// The refused posts used no bracket slot: the next three posts each earn 10.
	for _, post := range []string{"p3", "p4", "p5"} {
		if res := mustHandle(t, svc, "n"+post, post, 20); res.Outcome != earn.OutcomeAwarded || res.Amount != 10 {
			t.Errorf("%s after unban = %+v", post, res)
		}
	}
}

func TestUserEventReplayAndReuse(t *testing.T) {
	repo := newMemRepo()
	svc := ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return written })
	mustUserEvent(t, svc, "b1", ledger.EventUserBanned, 5)
	mustUserEvent(t, svc, "u6", ledger.EventUserUnbanned, 6)

	// The ban's replay returns its stored result and does not re-apply it.
	if res := mustUserEvent(t, svc, "b1", ledger.EventUserBanned, 5); !res.Duplicate || res.Outcome != ledger.OutcomeApplied {
		t.Errorf("replay = %+v", res)
	}
	if s := repo.statuses["u1"]; s.Banned || s.Version != 6 {
		t.Errorf("status after replay = %+v", s)
	}

	ev, raw := userEvent("b1", ledger.EventUserBanned, "u1", 7)
	_, err := svc.HandleEvent(context.Background(), ev, raw)
	if be, ok := apperr.As(err); !ok || be.Code != "VALIDATION_ERROR" || be.Message != "event_id reused with a different payload" {
		t.Fatalf("reused event_id = %v", err)
	}
	if s := repo.statuses["u1"]; s.Banned || s.Version != 6 {
		t.Errorf("status after refused reuse = %+v", s)
	}
}

func TestUnbanUnknownUserStoresNotBanned(t *testing.T) {
	repo := newMemRepo()
	svc := ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return written })
	if res := mustUserEvent(t, svc, "u3", ledger.EventUserUnbanned, 3); res.Outcome != ledger.OutcomeApplied {
		t.Fatalf("unban = %+v", res)
	}
	if s := repo.statuses["u1"]; s.Banned || s.Version != 3 || s.EventID != "u3" {
		t.Fatalf("status = %+v", s)
	}
	// A ban older than that unban arrives late: ignored.
	if res := mustUserEvent(t, svc, "b2", ledger.EventUserBanned, 2); res.Outcome != ledger.OutcomeStaleVersion {
		t.Errorf("late ban = %+v", res)
	}
	if res := mustHandle(t, svc, "e1", "p1", 20); res.Outcome != earn.OutcomeAwarded {
		t.Errorf("post = %+v", res)
	}
}

// A kill switch is checked before the ban, so a paused post of a banned user says paused.
func TestPausedBeforeBanned(t *testing.T) {
	repo := newMemRepo()
	svc := ledger.NewService(repo, offSwitches{"earn.rule.post": true}, earn.Default, func() time.Time { return written })
	mustUserEvent(t, svc, "b1", ledger.EventUserBanned, 1)
	if res := mustHandle(t, svc, "e1", "p1", 20); res.Outcome != earn.OutcomePaused {
		t.Errorf("post = %+v, want paused", res)
	}
}

func TestUserEventRejects(t *testing.T) {
	svc := ledger.NewService(nil, offSwitches{}, earn.Default, func() time.Time { return written })
	for name, data := range map[string]string{
		"data not an object": `[1]`,
		"no user id":         `{"version":1}`,
		"no version":         `{"user_id":"u1"}`,
		"zero version":       `{"user_id":"u1","version":0}`,
		"negative version":   `{"user_id":"u1","version":-3}`,
		"fractional version": `{"user_id":"u1","version":1.5}`,
		"version as string":  `{"user_id":"u1","version":"2"}`,
	} {
		t.Run(name, func(t *testing.T) {
			ev := ledger.Event{EventID: "e", Type: ledger.EventUserBanned, OccurredAt: occurred, Data: []byte(data)}
			_, err := svc.HandleEvent(context.Background(), ev, nil)
			if be, ok := apperr.As(err); !ok || be.Code != "VALIDATION_ERROR" {
				t.Fatalf("err = %v, want VALIDATION_ERROR", err)
			}
		})
	}
}

func TestUserEventRepoFailureRollsBack(t *testing.T) {
	for _, method := range []string{"ApplyUserStatus", "CompleteInboundEvent"} {
		t.Run(method, func(t *testing.T) {
			repo := newMemRepo()
			repo.failOn = method
			svc := ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return written })
			ev, raw := userEvent("b1", ledger.EventUserBanned, "u1", 1)
			if _, err := svc.HandleEvent(context.Background(), ev, raw); err != errFail { //nolint:errorlint // the fake returns the sentinel itself
				t.Fatalf("err = %v", err)
			}
			if len(repo.events) != 0 || len(repo.statuses) != 0 {
				t.Errorf("written despite the failure: events %d, statuses %d", len(repo.events), len(repo.statuses))
			}
		})
	}
	t.Run("UserBanned", func(t *testing.T) {
		repo := newMemRepo()
		repo.failOn = "UserBanned"
		svc := ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return written })
		if _, err := handle(t, svc, "e1", "p1", 20); err != errFail { //nolint:errorlint // the fake returns the sentinel itself
			t.Fatalf("err = %v", err)
		}
		if len(repo.events) != 0 || len(repo.decisions) != 0 {
			t.Errorf("written despite the failure")
		}
	})
}

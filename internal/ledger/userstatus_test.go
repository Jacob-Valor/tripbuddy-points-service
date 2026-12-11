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
	for name, data := range map[string]string{
		"data not an object": `[1]`,
		"no user id":         `{"version":1}`,
		"no version":         `{"user_id":"u1"}`,
		"zero version":       `{"user_id":"u1","version":0}`,
		"negative version":   `{"user_id":"u1","version":-3}`,
		"fractional version": `{"user_id":"u1","version":1.5}`,
		"version as string":  `{"user_id":"u1","version":"2"}`,
		"timed, no until":    `{"user_id":"u1","version":1,"kind":"timed"}`,
		"timed, null until":  `{"user_id":"u1","version":1,"kind":"timed","until":null}`,
		"until at the ban":   `{"user_id":"u1","version":1,"kind":"timed","until":"2026-11-23T03:00:00Z"}`,
		"until not a time":   `{"user_id":"u1","version":1,"kind":"timed","until":"next week"}`,
	} {
		t.Run(name, func(t *testing.T) {
			repo := newMemRepo()
			svc := ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return written })
			ev := ledger.Event{EventID: "e", Type: ledger.EventUserBanned, OccurredAt: occurred, Data: []byte(data)}
			raw := fmt.Sprintf(`{"event_id":"e","type":%q,"occurred_at":%q,"data":%s}`, ev.Type, occurred.Format(time.RFC3339), data)
			_, err := svc.HandleEvent(context.Background(), ev, []byte(raw))
			if be, ok := apperr.As(err); !ok || be.Code != "VALIDATION_ERROR" {
				t.Fatalf("err = %v, want VALIDATION_ERROR", err)
			}
			if len(repo.statuses) != 0 || len(repo.bans) != 0 {
				t.Errorf("stored despite the refusal: %+v %+v", repo.statuses, repo.bans)
			}
		})
	}
}

func TestUserEventRepoFailureRollsBack(t *testing.T) {
	for _, method := range []string{"ApplyUserStatus", "Banned", "CompleteInboundEvent"} {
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

// TestBanHoldPortFollowsAppliedEvents: the ban hold port is called only for a user event that
// changed user_status, with user.banned's kind and until; a stale ban or unban never reaches it, and
// user.unbanned ignores the ban fields. A kind points does not know (or null) still bans and reaches
// the port as no kind, and until reaches it only with a timed ban (owner, proposal 7).
func TestBanHoldPortFollowsAppliedEvents(t *testing.T) {
	repo := newMemRepo()
	svc := ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return written })
	until := time.Date(2027, 1, 15, 17, 0, 0, 0, time.UTC)
	for _, ev := range []struct {
		id, typ, data, outcome string
	}{
		{"b3", ledger.EventUserBanned, `{"user_id":"u1","version":3}`, ledger.OutcomeApplied},
		{"b5", ledger.EventUserBanned, `{"user_id":"u1","version":5,"kind":"timed","until":"2027-01-15T17:00:00Z"}`, ledger.OutcomeApplied},
		{"b4", ledger.EventUserBanned, `{"user_id":"u1","version":4,"kind":"cheating"}`, ledger.OutcomeStaleVersion},
		{"n5", ledger.EventUserUnbanned, `{"user_id":"u1","version":5}`, ledger.OutcomeStaleVersion},
		{"n6", ledger.EventUserUnbanned, `{"user_id":"u1","version":6,"kind":"spam","until":"soon"}`, ledger.OutcomeApplied},
		{"b7", ledger.EventUserBanned, `{"user_id":"u1","version":7,"kind":"cheating","until":null}`, ledger.OutcomeApplied},
		{"b8", ledger.EventUserBanned, `{"user_id":"u1","version":8,"kind":"suspended","until":"2027-01-15T17:00:00Z"}`, ledger.OutcomeApplied},
		{"b9", ledger.EventUserBanned, `{"user_id":"u1","version":9,"kind":null,"until":null}`, ledger.OutcomeApplied},
		{"b10", ledger.EventUserBanned, `{"user_id":"u1","version":10,"kind":"cheating","until":"2027-01-15T17:00:00Z"}`, ledger.OutcomeApplied},
		{"b11", ledger.EventUserBanned, `{"user_id":"u1","version":11,"until":"2026-01-01T00:00:00Z"}`, ledger.OutcomeApplied},
	} {
		raw := fmt.Sprintf(`{"event_id":%q,"type":%q,"occurred_at":%q,"data":%s}`, ev.id, ev.typ, occurred.Format(time.RFC3339), ev.data)
		res, err := svc.HandleEvent(context.Background(), ledger.Event{EventID: ev.id, Type: ev.typ, OccurredAt: occurred, Data: []byte(ev.data)}, []byte(raw))
		if err != nil || res.Outcome != ev.outcome {
			t.Fatalf("%s = %+v, %v; want %s", ev.id, res, err, ev.outcome)
		}
	}
	want := []banCall{
		{op: "banned", user: "u1", event: "b3", at: occurred},
		{op: "banned", user: "u1", event: "b5", kind: "timed", until: &until, at: occurred},
		{op: "unbanned", user: "u1", event: "n6", at: written},
		{op: "banned", user: "u1", event: "b7", kind: "cheating", at: occurred},
		{op: "banned", user: "u1", event: "b8", at: occurred},
		{op: "banned", user: "u1", event: "b9", at: occurred},
		{op: "banned", user: "u1", event: "b10", kind: "cheating", at: occurred},
		{op: "banned", user: "u1", event: "b11", at: occurred},
	}
	if len(repo.bans) != len(want) {
		t.Fatalf("port calls = %+v", repo.bans)
	}
	for i, c := range repo.bans {
		w := want[i]
		if c.op != w.op || c.user != w.user || c.event != w.event || c.kind != w.kind || !c.at.Equal(w.at) ||
			(c.until == nil) != (w.until == nil) || (c.until != nil && !c.until.Equal(*w.until)) {
			t.Errorf("call %d = %+v, want %+v", i, c, w)
		}
	}
	if s := repo.statuses["u1"]; !s.Banned || s.Version != 11 {
		t.Errorf("user_status = %+v, want banned at v11", s)
	}
}

package ledger_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
)

// Rejected events never reach storage, so the service runs here without a repo.
func TestHandleEventRejects(t *testing.T) {
	at := time.Date(2026, 11, 23, 3, 0, 0, 0, time.UTC)
	valid := `{"post_id":"p1","user_id":"u1","place_tagged":true,"new_media_count":1,"caption_length":12,"phone_verified":true}`
	tests := []struct {
		name string
		ev   ledger.Event
		code string
	}{
		{"no event id", ledger.Event{Type: ledger.EventPostCreated, OccurredAt: at, Data: []byte(valid)}, "VALIDATION_ERROR"},
		{"unknown type", ledger.Event{EventID: "e", Type: "post.liked", OccurredAt: at, Data: []byte(valid)}, "UNKNOWN_EVENT_TYPE"},
		{"no occurred_at", ledger.Event{EventID: "e", Type: ledger.EventPostCreated, Data: []byte(valid)}, "VALIDATION_ERROR"},
		{"data not an object", ledger.Event{EventID: "e", Type: ledger.EventPostCreated, OccurredAt: at, Data: []byte(`[1]`)}, "VALIDATION_ERROR"},
		{"no post id", ledger.Event{EventID: "e", Type: ledger.EventPostCreated, OccurredAt: at, Data: []byte(`{"user_id":"u1"}`)}, "VALIDATION_ERROR"},
		{"negative media", ledger.Event{EventID: "e", Type: ledger.EventPostCreated, OccurredAt: at,
			Data: []byte(`{"post_id":"p1","user_id":"u1","new_media_count":-1}`)}, "VALIDATION_ERROR"},
	}
	svc := ledger.NewService(nil, offSwitches{}, earn.Default, func() time.Time { return at })
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.HandleEvent(context.Background(), tc.ev, nil)
			be, ok := ledger.IsBusinessError(err)
			if !ok || be.Code != tc.code {
				t.Fatalf("err = %v, want %s", err, tc.code)
			}
		})
	}
}

var (
	occurred = time.Date(2026, 11, 23, 3, 0, 0, 0, time.UTC)
	written  = occurred.Add(time.Hour)
)

func postEvent(eventID, postID string, caption int) (ledger.Event, []byte) {
	return postEventAt(eventID, postID, caption, occurred)
}

func postEventAt(eventID, postID string, caption int, at time.Time) (ledger.Event, []byte) {
	data := fmt.Sprintf(`{"post_id":%q,"user_id":"u1","place_tagged":true,"new_media_count":1,"caption_length":%d,"phone_verified":true}`, postID, caption)
	raw := fmt.Sprintf(`{"event_id":%q,"type":"post.created","occurred_at":%q,"data":%s}`, eventID, at.Format(time.RFC3339Nano), data)
	return ledger.Event{EventID: eventID, Type: ledger.EventPostCreated, OccurredAt: at, Data: []byte(data)}, []byte(raw)
}

func handle(t *testing.T, svc *ledger.Service, eventID, postID string, caption int) (ledger.EventResult, error) {
	t.Helper()
	ev, raw := postEvent(eventID, postID, caption)
	return svc.HandleEvent(context.Background(), ev, raw)
}

func mustHandle(t *testing.T, svc *ledger.Service, eventID, postID string, caption int) ledger.EventResult {
	t.Helper()
	res, err := handle(t, svc, eventID, postID, caption)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestHandleEventBooksPost(t *testing.T) {
	repo := newMemRepo()
	svc := ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return written.Add(500 * time.Nanosecond) })
	res := mustHandle(t, svc, "e1", "p1", 20)
	if res.Outcome != earn.OutcomeAwarded || res.Amount != 10 || res.EntryID == nil || res.ActionDay != "2026-11-23" ||
		res.RuleKey != "post:p1:earn:u1:1" || res.Duplicate {
		t.Fatalf("result = %+v", res)
	}
	e := repo.entries[0]
	if !e.CreatedAt.Equal(written) || !e.SpendableAfter.Equal(written.Add(7*24*time.Hour)) {
		t.Errorf("created_at %s spendable_after %s: want one microsecond-truncated write instant", e.CreatedAt, e.SpendableAfter)
	}
	if e.Type != ledger.TypeEarn || e.Category != earn.CategoryCreate || e.FundedBy != ledger.FundedTripbuddy || e.Reason != ledger.ReasonPost {
		t.Errorf("entry = %+v", e)
	}
	if w := repo.wallets["u1"]; w.Balance != 10 || !w.LastActivityAt.Equal(e.CreatedAt) {
		t.Errorf("wallet = %+v", w)
	}
}

func TestHandleEventDuplicates(t *testing.T) {
	repo := newMemRepo()
	svc := ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return written })
	first := mustHandle(t, svc, "e1", "p1", 20)

	again := mustHandle(t, svc, "e1", "p1", 20)
	if !again.Duplicate || again.Amount != first.Amount || *again.EntryID != *first.EntryID {
		t.Errorf("replay = %+v", again)
	}
	// Same event re-encoded: same canonical hash.
	_, raw := postEvent("e1", "p1", 20)
	ev, _ := postEvent("e1", "p1", 20)
	reencoded := append([]byte(" \n"), raw...)
	if res, err := svc.HandleEvent(context.Background(), ev, reencoded); err != nil || !res.Duplicate {
		t.Errorf("re-encoded replay = %+v %v", res, err)
	}
	// Same event_id, different payload.
	_, err := handle(t, svc, "e1", "p1", 21)
	if be, ok := ledger.IsBusinessError(err); !ok || be.Message != "event_id reused with a different payload" {
		t.Errorf("changed payload err = %v", err)
	}
	// Same post, new event_id.
	if res := mustHandle(t, svc, "e2", "p1", 20); res.Outcome != earn.OutcomeAlreadyProcessed || res.Amount != 0 || res.Duplicate {
		t.Errorf("same post new event = %+v", res)
	}
	if len(repo.entries) != 1 || repo.wallets["u1"].Balance != 10 {
		t.Errorf("entries %d balance %d", len(repo.entries), repo.wallets["u1"].Balance)
	}
}

func TestHandleEventDayBrackets(t *testing.T) {
	repo := newMemRepo()
	svc := ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return written })
	if res := mustHandle(t, svc, "short", "p-short", 3); res.Outcome != earn.OutcomeCaptionTooShort {
		t.Fatalf("short caption = %+v", res)
	}
	var amounts []int
	for i := range 7 {
		amounts = append(amounts, mustHandle(t, svc, fmt.Sprintf("e%d", i), fmt.Sprintf("p%d", i), 20).Amount)
	}
	if fmt.Sprint(amounts) != "[10 10 10 5 5 0 0]" {
		t.Errorf("amounts = %v", amounts)
	}
}

func TestHandleEventEntryAlreadyBooked(t *testing.T) {
	repo := newMemRepo()
	repo.entries = append(repo.entries, ledger.NewEntry{UserID: "u1", RuleKey: "post:p1:earn:u1:1", Amount: 10})
	svc := ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return written })
	if res := mustHandle(t, svc, "e1", "p1", 20); res.Outcome != earn.OutcomeAlreadyProcessed || res.Amount != 0 {
		t.Errorf("result = %+v", res)
	}
}

func TestHandleEventRollsBackOnRepoError(t *testing.T) {
	for _, method := range []string{"InTx", "InsertInboundEvent", "LockWallet", "PostDecidedBefore", "CountQualifiedPostsOnDay",
		"SumCountingEarnOnDay", "InsertEntry", "ApplyToWallet", "RecordPostDecision", "CompleteInboundEvent"} {
		t.Run(method, func(t *testing.T) {
			repo := newMemRepo()
			repo.failOn = method
			svc := ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return written })
			if _, err := handle(t, svc, "e1", "p1", 20); !errors.Is(err, errFail) {
				t.Fatalf("err = %v", err)
			}
			if len(repo.events)+len(repo.entries)+len(repo.decisions)+len(repo.wallets) != 0 {
				t.Errorf("state left after rollback: %+v", repo)
			}
		})
	}
	t.Run("StoredInboundEvent", func(t *testing.T) {
		repo := newMemRepo()
		svc := ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return written })
		mustHandle(t, svc, "e1", "p1", 20)
		repo.failOn = "StoredInboundEvent"
		if _, err := handle(t, svc, "e1", "p1", 20); !errors.Is(err, errFail) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("corrupt stored result", func(t *testing.T) {
		repo := newMemRepo()
		svc := ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return written })
		mustHandle(t, svc, "e1", "p1", 20)
		e := repo.events["e1"]
		e.Result = []byte("not json")
		repo.events["e1"] = e
		if _, err := handle(t, svc, "e1", "p1", 20); err == nil {
			t.Error("want a decode error")
		}
	})
}

func TestHandleEventInvalidBody(t *testing.T) {
	ev, _ := postEvent("e1", "p1", 20)
	_, err := ledger.NewService(newMemRepo(), offSwitches{}, earn.Default, nil).HandleEvent(context.Background(), ev, []byte("{not json"))
	if be, ok := ledger.IsBusinessError(err); !ok || be.Code != "VALIDATION_ERROR" {
		t.Errorf("err = %v", err)
	}
}

func TestWallet(t *testing.T) {
	repo := newMemRepo()
	clock := written
	svc := ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return clock })
	ctx := context.Background()

	if v, err := svc.Wallet(ctx, "nobody"); err != nil || v != (ledger.WalletView{}) {
		t.Errorf("no wallet = %+v %v", v, err)
	}
	mustHandle(t, svc, "e1", "p1", 20)
	if v, _ := svc.Wallet(ctx, "u1"); v.Balance != 10 || v.Locked != 10 || v.Spendable != 0 || v.LastActivityAt == nil {
		t.Errorf("locked wallet = %+v", v)
	}
	clock = written.Add(7*24*time.Hour + time.Second)
	if v, _ := svc.Wallet(ctx, "u1"); v.Locked != 0 || v.Spendable != 10 {
		t.Errorf("unlocked wallet = %+v", v)
	}
	// locked never exceeds the balance (e.g. after a spend).
	w := repo.wallets["u1"]
	w.Balance = 4
	repo.wallets["u1"] = w
	clock = written
	if v, _ := svc.Wallet(ctx, "u1"); v.Locked != 4 || v.Spendable != 0 {
		t.Errorf("clamped wallet = %+v", v)
	}
	for _, method := range []string{"InSnapshot", "GetWallet", "LockedPoints"} {
		repo.failOn = method
		if _, err := svc.Wallet(ctx, "u1"); !errors.Is(err, errFail) {
			t.Errorf("%s failure: err = %v", method, err)
		}
	}
	repo.failOn = "Ping"
	if err := svc.Ping(ctx); !errors.Is(err, errFail) {
		t.Errorf("ping err = %v", err)
	}
}

func TestHandleEventOccurredAtWindow(t *testing.T) {
	now := written
	maxFuture := now.Add(earn.Default.MaxFutureSkew)
	oldest := now.Add(-earn.Default.MaxEventAge)
	tests := []struct {
		name string
		at   time.Time
		msg  string // "" = accepted
	}{
		{"now", now, ""},
		{"exactly max future skew", maxFuture, ""},
		{"just past max future skew", maxFuture.Add(time.Nanosecond), "occurred_at is in the future"},
		{"exactly max age", oldest, ""},
		{"just older than max age", oldest.Add(-time.Nanosecond), "occurred_at is too old"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := newMemRepo()
			svc := ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return now })
			ev, raw := postEventAt("e1", "p1", 20, tc.at)
			res, err := svc.HandleEvent(context.Background(), ev, raw)
			if tc.msg == "" {
				if err != nil || res.Amount != 10 {
					t.Fatalf("accepted bound: %+v %v", res, err)
				}
				return
			}
			be, ok := ledger.IsBusinessError(err)
			if !ok || be.Code != "VALIDATION_ERROR" || be.Message != tc.msg {
				t.Fatalf("err = %v, want VALIDATION_ERROR %q", err, tc.msg)
			}
			if len(repo.events) != 0 || len(repo.wallets) != 0 {
				t.Fatalf("rejected event was written: %+v", repo)
			}
			// The producer fixes its clock and re-sends the same event_id: accepted, not a duplicate.
			ev, raw = postEventAt("e1", "p1", 20, now)
			if res, err := svc.HandleEvent(context.Background(), ev, raw); err != nil || res.Duplicate || res.Amount != 10 {
				t.Fatalf("corrected re-send: %+v %v", res, err)
			}
		})
	}
}

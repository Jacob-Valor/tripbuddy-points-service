package ledger_test

import (
	"context"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
)

func seedEntries(repo *memRepo, at time.Time, types ...string) {
	for i, typ := range types {
		repo.entries = append(repo.entries, ledger.NewEntry{
			UserID: "u1", Type: typ, Amount: 10, RuleKey: "k" + string(rune('a'+i)),
			SourceType: "post", SourceID: "p" + string(rune('a'+i)), CreatedAt: at,
		})
	}
}

func TestFeedReturnsEntriesAfterCursor(t *testing.T) {
	repo := newMemRepo()
	written := time.Date(2026, 11, 23, 3, 0, 0, 0, time.UTC)
	seedEntries(repo, written, "earn", "take_back", "admin")
	svc := ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return written.Add(time.Minute) })

	items, err := svc.Feed(context.Background(), 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].ID != 2 || items[1].ID != 3 {
		t.Fatalf("items = %+v", items)
	}
	if items[0].Type != "points.taken_back" || items[1].Type != "points.adjusted" {
		t.Errorf("types = %q, %q", items[0].Type, items[1].Type)
	}
	if items[0].SourceID != "pb" || items[0].RuleKey != "kb" || !items[0].CreatedAt.Equal(written) {
		t.Errorf("item = %+v", items[0])
	}
}

func TestFeedLimitBounds(t *testing.T) {
	repo := newMemRepo()
	written := time.Date(2026, 11, 23, 3, 0, 0, 0, time.UTC)
	seedEntries(repo, written, "earn", "earn", "earn")
	svc := ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return written.Add(time.Minute) })

	items, err := svc.Feed(context.Background(), 0, 2)
	if err != nil || len(items) != 2 {
		t.Fatalf("limit 2: %d items, %v", len(items), err)
	}
	for _, bad := range []int{-1, ledger.MaxFeedLimit + 1} {
		_, err := svc.Feed(context.Background(), 0, bad)
		if be, ok := ledger.IsBusinessError(err); !ok || be.Code != "VALIDATION_ERROR" {
			t.Errorf("limit %d: err = %v", bad, err)
		}
	}
	if _, err := svc.Feed(context.Background(), -1, 10); err == nil {
		t.Error("negative cursor accepted")
	}
}

// Ids are taken before commit, so a row with a lower id can become visible after a higher one.
// The feed only shows rows older than the horizon so a reader's cursor never jumps over one.
func TestFeedHidesFreshRows(t *testing.T) {
	repo := newMemRepo()
	written := time.Date(2026, 11, 23, 3, 0, 0, 0, time.UTC)
	seedEntries(repo, written, "earn")
	clock := written.Add(ledger.FeedHorizon - time.Millisecond)
	svc := ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return clock })

	if items, _ := svc.Feed(context.Background(), 0, 10); len(items) != 0 {
		t.Fatalf("fresh row shown: %+v", items)
	}
	clock = written.Add(ledger.FeedHorizon + time.Millisecond)
	if items, _ := svc.Feed(context.Background(), 0, 10); len(items) != 1 {
		t.Fatalf("row hidden after horizon: %+v", items)
	}
}

func TestUserEntriesNewestFirstWithCursor(t *testing.T) {
	repo := newMemRepo()
	written := time.Date(2026, 11, 23, 3, 0, 0, 0, time.UTC)
	seedEntries(repo, written, "earn", "earn", "admin")
	repo.entries = append(repo.entries, ledger.NewEntry{UserID: "u2", Type: "earn", Amount: 5, RuleKey: "other", CreatedAt: written})
	svc := ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return written })

	page, err := svc.UserEntries(context.Background(), "u1", 0, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(page) != 2 || page[0].ID != 3 || page[1].ID != 2 || page[0].Type != "admin" {
		t.Fatalf("page 1 = %+v", page)
	}
	page, err = svc.UserEntries(context.Background(), "u1", page[1].ID, 2)
	if err != nil || len(page) != 1 || page[0].ID != 1 {
		t.Fatalf("page 2 = %+v %v", page, err)
	}
	if _, err := svc.UserEntries(context.Background(), "", 0, 10); err == nil {
		t.Error("empty user accepted")
	}
}

// A writer that waits on a hot wallet row must not get a created_at from before the wait: the feed
// hides rows by created_at, so the time between created_at and commit must stay short.
func TestCreatedAtIsTakenAfterTheWalletLock(t *testing.T) {
	start := time.Date(2026, 11, 23, 3, 0, 0, 0, time.UTC)
	clock := start
	now := func() time.Time { return clock }
	afterWait := start.Add(4 * time.Second)

	repo := newMemRepo()
	repo.onLock = func() { clock = afterWait }
	ev, raw := postEvent("e1", "p1", 20)
	if _, err := ledger.NewService(repo, offSwitches{}, earn.Default, now).HandleEvent(context.Background(), ev, raw); err != nil {
		t.Fatal(err)
	}
	if got := repo.entries[0].CreatedAt; !got.Equal(afterWait) {
		t.Errorf("earn created_at = %v, want the instant after the lock %v", got, afterWait)
	}

	clock = start
	repo2 := newMemRepo()
	repo2.onLock = func() { clock = afterWait }
	if _, err := applyOne(t, ledger.NewService(repo2, offSwitches{}, earn.Default, now),
		ledger.Adjustment{ID: "a1", UserID: "u1", Amount: 5, Reason: "event prize", ApprovedBy: "b"}); err != nil {
		t.Fatal(err)
	}
	if got := repo2.entries[0].CreatedAt; !got.Equal(afterWait) {
		t.Errorf("adjustment created_at = %v, want %v", got, afterWait)
	}
}

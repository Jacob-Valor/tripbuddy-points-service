package ledger_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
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
		if be, ok := apperr.As(err); !ok || be.Code != "VALIDATION_ERROR" {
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
	clock := written.Add(15*time.Second - time.Millisecond)
	svc := ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return clock })

	if items, _ := svc.Feed(context.Background(), 0, 10); len(items) != 0 {
		t.Fatalf("fresh row shown: %+v", items)
	}
	clock = written.Add(15*time.Second + time.Millisecond)
	if items, _ := svc.Feed(context.Background(), 0, 10); len(items) != 1 {
		t.Fatalf("row hidden after horizon: %+v", items)
	}
}

// created_at is taken before the insert, so a later id can carry an earlier created_at. A row that
// is still too new hides every row after it, or the reader's cursor would jump over it for good.
func TestFeedStopsAtFirstFreshRow(t *testing.T) {
	repo := newMemRepo()
	written := time.Date(2026, 11, 23, 3, 0, 0, 0, time.UTC)
	seedEntries(repo, written, "earn")                         // id 1
	seedEntries(repo, written.Add(2*time.Millisecond), "earn") // id 2: took its time last, inserted first
	seedEntries(repo, written, "earn")                         // id 3
	clock := written.Add(ledger.FeedHorizon + time.Millisecond)
	svc := ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return clock })

	items, err := svc.Feed(context.Background(), 0, 10)
	if err != nil || len(items) != 1 || items[0].ID != 1 {
		t.Fatalf("items = %+v, %v; want only id 1 until id 2 is old enough", items, err)
	}
	clock = written.Add(ledger.FeedHorizon + 3*time.Millisecond)
	if items, _ := svc.Feed(context.Background(), 1, 10); len(items) != 2 || items[0].ID != 2 {
		t.Fatalf("after the horizon: %+v, want ids 2 and 3", items)
	}
}

// The horizon is taken before the read: a row still committing when the snapshot is taken is not in
// the page, so only the horizon keeps the cursor before it. A clock read after a slow read would let
// younger rows through.
func TestFeedHorizonIsTakenBeforeTheRead(t *testing.T) {
	repo := newMemRepo()
	written := time.Date(2026, 11, 23, 3, 0, 0, 0, time.UTC)
	seedEntries(repo, written, "earn")
	clock := written.Add(ledger.FeedHorizon - time.Millisecond) // still fresh when the read starts
	repo.onRead = func() { clock = clock.Add(5 * time.Second) } // the read itself takes 5 s
	svc := ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return clock })

	if items, _ := svc.Feed(context.Background(), 0, 10); len(items) != 0 {
		t.Fatalf("row fresh at the start of the read was served: %+v", items)
	}
}

// The staff wallet view pages a user's entries; a missing or out-of-range limit gets the default page.
func TestUserEntriesPageSize(t *testing.T) {
	repo := newMemRepo()
	written := time.Date(2026, 11, 23, 3, 0, 0, 0, time.UTC)
	seedEntries(repo, written, slices.Repeat([]string{"earn"}, 60)...)
	svc := ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return written })
	ctx := context.Background()

	for limit, want := range map[int]int{0: 50, -1: 50, 501: 60, 500: 60, 2: 2} {
		if page, err := svc.UserEntries(ctx, "u1", 0, limit); err != nil || len(page) != want {
			t.Errorf("limit %d: %d entries %v, want %d", limit, len(page), err, want)
		}
	}
	_, err := svc.UserEntries(ctx, "", 0, 10)
	if be, ok := apperr.As(err); !ok || be.Code != "VALIDATION_ERROR" {
		t.Errorf("empty user: err = %v", err)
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
	if _, err := applyWith(t, repo2, ledger.NewService(repo2, offSwitches{}, earn.Default, now),
		ledger.Adjustment{ID: "a1", UserID: "u1", Amount: 5, Reason: "event prize"}); err != nil {
		t.Fatal(err)
	}
	if got := repo2.entries[0].CreatedAt; !got.Equal(afterWait) {
		t.Errorf("adjustment created_at = %v, want %v", got, afterWait)
	}
}

// Every entry type has a feed event; a type that does not is an error, not an item with no type.
func TestFeedNamesEveryEntryType(t *testing.T) {
	repo := newMemRepo()
	written := time.Date(2026, 11, 23, 3, 0, 0, 0, time.UTC)
	seedEntries(repo, written, ledger.EntryTypes...)
	svc := ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return written.Add(time.Minute) })
	items, err := svc.Feed(context.Background(), 0, 0)
	if err != nil || len(items) != len(ledger.EntryTypes) {
		t.Fatalf("%d items, err %v", len(items), err)
	}
	for _, it := range items {
		if it.Type == "" {
			t.Errorf("item %d has no type", it.ID)
		}
	}

	repo = newMemRepo()
	seedEntries(repo, written, "bonus")
	svc = ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return written.Add(time.Minute) })
	if _, err := svc.Feed(context.Background(), 0, 0); err == nil {
		t.Error("an entry type with no feed event was served")
	}
}

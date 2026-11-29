package pgrepo_test

import (
	"context"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
)

func TestFeedReadsCommittedEntriesInIDOrder(t *testing.T) {
	requireDB(t)
	ctx := context.Background()
	u := user(t)
	send(t, service(t0), u, post{eventID: "e1", postID: "p1", at: t0})
	send(t, service(t0), u, post{eventID: "e2", postID: "p2", at: t0})

	var before int64
	if err := pool.QueryRow(ctx, `SELECT min(id) - 1 FROM point_entries WHERE user_id = $1`, u).Scan(&before); err != nil {
		t.Fatal(err)
	}
	later := service(t0.Add(time.Minute))
	items, err := later.Feed(ctx, before, ledger.MaxFeedLimit)
	if err != nil {
		t.Fatal(err)
	}
	var mine []ledger.FeedItem
	for _, it := range items {
		if it.UserID == u {
			mine = append(mine, it)
		}
	}
	if len(mine) == 0 || mine[0].Type != "points.earned" || mine[0].SourceID != "p1" {
		t.Fatalf("feed = %+v", mine)
	}
	for i := 1; i < len(items); i++ {
		if items[i].ID <= items[i-1].ID {
			t.Fatalf("not ascending at %d: %+v", i, items)
		}
	}

	hidden, err := service(t0).Feed(ctx, before, ledger.MaxFeedLimit)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range hidden {
		if it.UserID == u {
			t.Fatalf("entry written at t0 shown at t0: %+v", it)
		}
	}
}

func TestUserEntriesOnPostgres(t *testing.T) {
	requireDB(t)
	ctx := context.Background()
	u := user(t)
	for _, p := range []post{{eventID: "e1", postID: "p1", at: t0}, {eventID: "e2", postID: "p2", at: t0}, {eventID: "e3", postID: "p3", at: t0}} {
		send(t, service(t0), u, p)
	}
	page, err := service(t0).UserEntries(ctx, u, 0, 2)
	if err != nil || len(page) != 2 || page[0].ID <= page[1].ID || page[0].SourceID != "p3" || page[0].Category != "create" || page[0].Reason == "" {
		t.Fatalf("page 1 = %+v %v", page, err)
	}
	if lock := page[0].SpendableAfter; lock == nil || !lock.Equal(t0.Add(7*24*time.Hour)) {
		t.Errorf("spendable_after = %v, want write time + 7 days", lock)
	}
	rest, err := service(t0).UserEntries(ctx, u, page[1].ID, 10)
	if err != nil || len(rest) != 1 || rest[0].SourceID != "p1" {
		t.Fatalf("page 2 = %+v %v", rest, err)
	}
}

// Between created_at and commit a transaction may run for up to the API transaction_timeout (the
// same value as statement_timeout); the feed must hide rows at least that long, or a reader can
// pass a lower id that is still committing.
func TestFeedHorizonExceedsStatementTimeout(t *testing.T) {
	p := pgutil.API(1)
	if ledger.FeedHorizon <= p.StatementTimeout || ledger.FeedHorizon <= p.TransactionTimeout {
		t.Errorf("FeedHorizon %v must exceed the API statement and transaction timeouts %+v", ledger.FeedHorizon, p)
	}
}

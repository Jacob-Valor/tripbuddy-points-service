package pgrepo_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
)

func signedDelete(userID, eventID, postID string, occurred time.Time) *http.Request {
	body := fmt.Sprintf(`{"event_id":%q,"type":"post.deleted","occurred_at":%q,"data":{"post_id":%q,"user_id":%q}}`,
		eventID, occurred.UTC().Format(time.RFC3339), postID, userID)
	return signedBody(eventID, body)
}

// takeBackRow is the post's take_back entry: what it reverses and how much it took.
func takeBackRow(t *testing.T, userID, postID string) (reverses pgtype.Int8, amount int, n int) {
	t.Helper()
	n = countRows(t, `SELECT count(*) FROM point_entries WHERE user_id = $1 AND type = 'take_back'`, userID)
	if n == 0 {
		return reverses, 0, 0
	}
	err := pool.QueryRow(context.Background(),
		`SELECT reverses_entry_id, amount FROM point_entries WHERE rule_key = $1`, earn.PostTakeBackRuleKey(postID, userID)).
		Scan(&reverses, &amount)
	if err != nil {
		t.Fatal(err)
	}
	return reverses, amount, n
}

// TestHTTPPostDeletedTakesBack: signed post.created then post.deleted through the HTTP endpoint
// on Postgres: the take-back reverses the earn entry, the wallet is back to 0 with nothing locked,
// a redelivery replays and a second post.deleted takes nothing (money rule 3).
func TestHTTPPostDeletedTakesBack(t *testing.T) {
	requireDB(t)
	u := user(t)
	h := router(pool)
	at := time.Now().Add(-time.Minute)

	created := eventResult(t, h, signedPost(u, u+":c1", "p1", at))
	if created.Outcome != earn.OutcomeAwarded || created.EntryID == nil {
		t.Fatalf("post.created = %+v", created)
	}
	deletedAt := time.Now() // a redelivery repeats the same body, so the same occurred_at
	res := eventResult(t, h, signedDelete(u, u+":d1", "p1", deletedAt))
	if res.Outcome != ledger.OutcomeTakenBack || res.Amount != -10 || res.WrittenOff != 0 || res.EntryID == nil ||
		res.RuleKey != earn.PostTakeBackRuleKey("p1", u) || res.Duplicate {
		t.Fatalf("post.deleted = %+v", res)
	}
	reverses, amount, n := takeBackRow(t, u, "p1")
	if n != 1 || amount != -10 || !reverses.Valid || reverses.Int64 != *created.EntryID {
		t.Fatalf("take_back rows %d: amount %d reverses %+v, want -10 reversing %d", n, amount, reverses, *created.EntryID)
	}

	if replay := eventResult(t, h, signedDelete(u, u+":d1", "p1", deletedAt)); !replay.Duplicate || replay.Amount != -10 {
		t.Errorf("redelivery = %+v", replay)
	}
	if again := eventResult(t, h, signedDelete(u, u+":d2", "p1", time.Now())); again.Outcome != earn.OutcomeAlreadyProcessed || again.Amount != 0 {
		t.Errorf("second post.deleted = %+v", again)
	}
	if _, _, n := takeBackRow(t, u, "p1"); n != 1 {
		t.Errorf("take_back rows = %d, want 1", n)
	}
	if v := wallet(t, service(time.Now()), u); v.Balance != 0 || v.Locked != 0 || v.Spendable != 0 {
		t.Errorf("wallet = %+v, want 0/0/0", v)
	}
	assertWalletMatchesLedger(t, u)
}

// TestHTTPPostDeletedClampsAndWritesOffOnce: with the shadow on, a staff debit left 3 of the
// post's 10 points; post.deleted takes the 3 (never below 0, money rule 2), writes off 7 once
// across redeliveries and a second post.deleted, and the funder accounts still equal the wallet.
func TestHTTPPostDeletedClampsAndWritesOffOnce(t *testing.T) {
	requireDB(t)
	shadowOn(t)
	u := user(t)
	h := router(pool)

	if res := eventResult(t, h, signedPost(u, u+":c1", "p1", time.Now().Add(-time.Minute))); res.Amount != 10 {
		t.Fatalf("post.created = %+v", res)
	}
	postEntry(t, service(time.Now()), ledger.NewEntry{UserID: u, Type: ledger.TypeAdmin, Category: ledger.CategoryAdmin, Amount: -7,
		RuleKey: u + ":adj:1", FundedBy: ledger.FundedTripbuddy, Reason: "Correction", SourceType: ledger.SourceAdjustment, SourceID: "a1"})

	deletedAt := time.Now() // a redelivery repeats the same body, so the same occurred_at
	res := eventResult(t, h, signedDelete(u, u+":d1", "p1", deletedAt))
	if res.Outcome != ledger.OutcomeTakenBack || res.Amount != -3 || res.WrittenOff != 7 || res.EntryID == nil {
		t.Fatalf("post.deleted = %+v", res)
	}
	eventResult(t, h, signedDelete(u, u+":d1", "p1", deletedAt))
	if again := eventResult(t, h, signedDelete(u, u+":d2", "p1", time.Now())); again.Outcome != earn.OutcomeAlreadyProcessed {
		t.Errorf("second post.deleted = %+v", again)
	}
	if n := countRows(t, `SELECT count(*) FROM fraud_write_offs WHERE user_id = $1`, u); n != 1 {
		t.Errorf("fraud_write_offs rows = %d, want 1", n)
	}
	if n := countRows(t, `SELECT COALESCE(sum(amount), 0) FROM fraud_write_offs WHERE user_id = $1 AND source = $2`,
		u, earn.PostTakeBackRuleKey("p1", u)); n != 7 {
		t.Errorf("written off %d, want 7", n)
	}
	if v := wallet(t, service(time.Now()), u); v.Balance != 0 {
		t.Errorf("wallet = %+v, want 0", v)
	}
	assertWalletMatchesLedger(t, u)
	if m := funderMismatch(t, u); m != nil {
		t.Errorf("funder accounts differ from the wallet: %+v", m)
	}
}

// TestHTTPPostDeletedBeforeCreated: a post.deleted processed before its post.created answers
// not_earned and decides the post; the late post.created earns nothing.
func TestHTTPPostDeletedBeforeCreated(t *testing.T) {
	requireDB(t)
	u := user(t)
	h := router(pool)

	if res := eventResult(t, h, signedDelete(u, u+":d1", "p1", time.Now())); res.Outcome != ledger.OutcomeNotEarned || res.Amount != 0 {
		t.Fatalf("post.deleted first = %+v", res)
	}
	if res := eventResult(t, h, signedPost(u, u+":c1", "p1", time.Now().Add(-time.Minute))); res.Outcome != earn.OutcomeAlreadyProcessed || res.Amount != 0 {
		t.Fatalf("late post.created = %+v", res)
	}
	if n := entries(t, u); n != 0 {
		t.Errorf("entries = %d, want 0", n)
	}
	if n := countRows(t, `SELECT count(*) FROM post_decisions WHERE user_id = $1 AND outcome = $2 AND NOT qualified`, u, ledger.DecisionDeleted); n != 1 {
		t.Errorf("post_deleted decisions = %d, want 1", n)
	}
}

// TestHTTPPostDeletedUnlocksWrittenOffPart: earn 10, staff −7, post.deleted (−3, 7 written off),
// staff +20 → the wallet view shows 20 spendable: the written-off rest of the earn is not locked
// any more (WalletWithLocked). Also when the take-back was clamped to nothing (staff −10).
func TestHTTPPostDeletedUnlocksWrittenOffPart(t *testing.T) {
	requireDB(t)
	for _, debited := range []int{7, 10} {
		t.Run(fmt.Sprintf("debited %d", debited), func(t *testing.T) {
			u := user(t)
			h := router(pool)
			adjust := func(key string, amount int) {
				postEntry(t, service(time.Now()), ledger.NewEntry{UserID: u, Type: ledger.TypeAdmin, Category: ledger.CategoryAdmin,
					Amount: amount, RuleKey: u + key, FundedBy: ledger.FundedTripbuddy, Reason: "Correction",
					SourceType: ledger.SourceAdjustment, SourceID: u + key})
			}
			if res := eventResult(t, h, signedPost(u, u+":c1", "p1", time.Now().Add(-time.Minute))); res.Amount != 10 {
				t.Fatalf("post.created = %+v", res)
			}
			adjust(":adj:1", -debited)
			if res := eventResult(t, h, signedDelete(u, u+":d1", "p1", time.Now())); res.Amount != debited-10 || res.WrittenOff != debited {
				t.Fatalf("post.deleted = %+v", res)
			}
			adjust(":adj:2", 20)

			w, env := do(t, h, walletGet(t, u))
			var view ledger.WalletView
			if err := json.Unmarshal(env.Data, &view); err != nil || w.Code != http.StatusOK {
				t.Fatalf("wallet: %d %s (%v)", w.Code, w.Body, err)
			}
			if view.Balance != 20 || view.Locked != 0 || view.Spendable != 20 {
				t.Errorf("wallet = %+v, want 20/0/20", view)
			}
		})
	}
}

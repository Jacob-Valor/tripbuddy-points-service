package pgrepo_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo"
)

type moveRow struct {
	ruleKey     string
	seq         int
	from, to    string
	funder      string
	amount      int
	ruleVersion int // 0 = NULL
}

// moveRows lists the user's entry moves by entry and seq; every move must carry its entry's
// created_at.
func moveRows(t *testing.T, userID string) []moveRow {
	t.Helper()
	rows, err := pool.Query(context.Background(), `
		SELECT e.rule_key, m.seq, m.from_account, m.to_account, m.funder, m.amount, COALESCE(m.rule_version, 0),
		       m.created_at = e.created_at
		FROM entry_moves m JOIN point_entries e ON e.id = m.entry_id
		WHERE e.user_id = $1 ORDER BY m.entry_id, m.seq`, userID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []moveRow
	for rows.Next() {
		var (
			r    moveRow
			same bool
		)
		if err := rows.Scan(&r.ruleKey, &r.seq, &r.from, &r.to, &r.funder, &r.amount, &r.ruleVersion, &same); err != nil {
			t.Fatal(err)
		}
		if !same {
			t.Errorf("move %+v: created_at differs from its entry's", r)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func moveMismatches(t *testing.T, userID string) []ledger.MoveMismatch {
	t.Helper()
	sum, err := ledger.ReconcileFunders(context.Background(), pgrepo.New(pool), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	var out []ledger.MoveMismatch
	for _, m := range sum.MoveMismatches {
		if m.UserID == userID {
			out = append(out, m)
		}
	}
	return out
}

// TestEntryMovesOnPostgres: switch on, a post earn (signed event), a TripBuddy earn and a sponsor
// earn, then a 500 spend paid sponsor first (20 / 480, rule_version 1). Each entry stores its moves
// in its own transaction; the retried spend stores none; reconcile finds every funder account
// equal to its moves.
func TestEntryMovesOnPostgres(t *testing.T) {
	requireDB(t)
	shadowOn(t)
	u := user(t)
	svc := shadowService(t0)

	earned := send(t, svc, u, post{eventID: "e1", postID: "p1", at: t0}).Amount
	if earned <= 0 || earned >= 480 {
		t.Fatalf("post earn %d", earned)
	}
	postEntry(t, svc, ledger.NewEntry{UserID: u, Type: ledger.TypeEarn, Category: earn.CategoryPlay, Amount: 480 - earned,
		RuleKey: u + ":game:1", FundedBy: ledger.FundedTripbuddy, Reason: "Game", SourceType: "game", SourceID: "g1"})
	postEntry(t, svc, ledger.NewEntry{UserID: u, Type: ledger.TypeEarn, Category: earn.CategoryPlay, Amount: 20,
		RuleKey: u + ":game:2", FundedBy: "sponsor:s_cola", Reason: "Sponsor game", SourceType: "game", SourceID: "g2"})
	// Eight days later the post's lock is over.
	later := shadowService(t0.Add(8 * 24 * time.Hour))
	if p := postEntry(t, later, spendEntry(u, u+":voucher:1", 500)); p.Amount != -500 {
		t.Fatalf("spend: %+v", p)
	}
	if again := postEntry(t, later, spendEntry(u, u+":voucher:1", 500)); !again.Duplicate {
		t.Fatalf("retried spend: %+v", again)
	}

	tb, cola := "user:"+u+":tripbuddy", "user:"+u+":sponsor:s_cola"
	want := []moveRow{
		{earn.PostRuleKey("p1", u), 1, "budget:content", tb, "tripbuddy", earned, 0},
		{u + ":game:1", 1, "budget:games", tb, "tripbuddy", 480 - earned, 0},
		{u + ":game:2", 1, "sponsor:s_cola", cola, "sponsor:s_cola", 20, 0},
		{u + ":voucher:1", 1, cola, "end:redeemed", "sponsor:s_cola", 20, 1},
		{u + ":voucher:1", 2, tb, "end:redeemed", "tripbuddy", 480, 1},
	}
	got := moveRows(t, u)
	if len(got) != len(want) {
		t.Fatalf("moves %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("move %d: %+v, want %+v", i, got[i], want[i])
		}
	}
	if m := moveMismatches(t, u); len(m) != 0 {
		t.Fatalf("funder accounts disagree with their moves: %+v", m)
	}

	// Behind the service's back: a funder account changed without a move is reported.
	if _, err := pool.Exec(context.Background(), `UPDATE funder_accounts SET balance = balance + 1 WHERE user_id = $1 AND funder = 'tripbuddy'`, u); err != nil {
		t.Fatal(err)
	}
	if m := moveMismatches(t, u); len(m) != 1 || m[0].Funder != "tripbuddy" || m[0].AccountBalance != 1 || m[0].MovesNet != 0 {
		t.Fatalf("mismatch %+v, want tripbuddy account 1 against moves 0", m)
	}
}

// TestEntryMovesAreAppendOnlyAndChecked: UPDATE, DELETE and TRUNCATE are refused by the trigger
// (M1); the CHECKs refuse a user -> user move (M8), a move into the same account (M3), a spend
// without its rule_version and a non-spend with one (M11), and a funder that is not the user side's.
func TestEntryMovesAreAppendOnlyAndChecked(t *testing.T) {
	requireDB(t)
	shadowOn(t)
	ctx := context.Background()
	u := user(t)
	svc := shadowService(t0)
	postEntry(t, svc, ledger.NewEntry{UserID: u, Type: ledger.TypeEarn, Category: earn.CategoryPlay, Amount: 5,
		RuleKey: u + ":game:1", FundedBy: ledger.FundedTripbuddy, Reason: "Game", SourceType: "game", SourceID: "g1"})
	var id int64
	if err := pool.QueryRow(ctx, `SELECT id FROM point_entries WHERE rule_key = $1`, u+":game:1").Scan(&id); err != nil {
		t.Fatal(err)
	}
	code := func(err error) string {
		var pe *pgconn.PgError
		if errors.As(err, &pe) {
			return pe.Code
		}
		return ""
	}
	for _, q := range []string{
		`UPDATE entry_moves SET amount = amount + 1 WHERE entry_id = $1`,
		`DELETE FROM entry_moves WHERE entry_id = $1`,
	} {
		if _, err := pool.Exec(ctx, q, id); code(err) != "23001" { // restrict_violation
			t.Errorf("%s: %v, want restrict_violation", q, err)
		}
	}
	if _, err := pool.Exec(ctx, `TRUNCATE entry_moves`); code(err) != "23001" {
		t.Errorf("TRUNCATE: %v, want restrict_violation", err)
	}
	tb := "user:" + u + ":tripbuddy"
	for name, m := range map[string][]any{
		"user to user":           {tb, "user:other:tripbuddy", "tripbuddy", nil},
		"same account":           {"end:redeemed", "end:redeemed", "tripbuddy", nil},
		"no user side":           {"budget:games", "end:redeemed", "tripbuddy", 1},
		"spend without version":  {tb, "end:redeemed", "tripbuddy", nil},
		"version on a take-back": {tb, "end:taken_back", "tripbuddy", 1},
		"funder of another side": {tb, "end:taken_back", "sponsor:s_cola", nil},
		"unknown account":        {tb, "end:lost", "tripbuddy", nil},
	} {
		_, err := pool.Exec(ctx, `INSERT INTO entry_moves (entry_id, seq, from_account, to_account, funder, amount, rule_version, created_at)
			VALUES ($1, 9, $2, $3, $4, 1, $5, now())`, id, m[0], m[1], m[2], m[3])
		if code(err) != "23514" { // check_violation
			t.Errorf("%s: %v, want check_violation", name, err)
		}
	}
}

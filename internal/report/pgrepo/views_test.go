package pgrepo_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/testpg"
	"github.com/paperplanehq/tripbuddy-points-service/internal/report/pgrepo"
)

// The ledger picture views (migration 00020, intent 0027) on a small known ledger, read as the roles
// that get them. November 2026 holds every kind of row; December holds one sponsor earn written at
// 23:30 UTC on 30 Nov, which is 1 Dec in Vientiane.

var (
	nov = time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	dec = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
)

// seedPicture writes the ledger and wallets below and returns the wallet total (57).
//
//	u1: earn daily 10, earn create 40, admin +5, spend −25, refund +5, expiry −3, admin −2  = 30
//	u2: earn play 30 (sponsor:s_cola), spend −20, take-back −10 of that earn (20 written off),
//	    earn play 20 (sponsor:s_cola) at 23:30 UTC 30 Nov = December in Laos           = 20
//	u3: earn visit 7 at 16:59 UTC 30 Nov = 23:59 Lao, still November                       = 7
func seedPicture(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	add := func(user, typ, category, fundedBy string, amount int, at time.Time, reverses *int64) int64 {
		t.Helper()
		seq++
		var cat any
		if category != "" {
			cat = category
		}
		var id int64
		err := owner.QueryRow(ctx, `
			INSERT INTO point_entries (user_id, type, category, funded_by, amount, rule_key, action_day, reason, source_type,
			                           source_id, created_at, reverses_entry_id)
			VALUES ($1, $2, $3, $4, $5, $6, ($7::timestamptz AT TIME ZONE 'Asia/Vientiane')::date, 'test', 'test', $6, $7, $8)
			RETURNING id`,
			user, typ, cat, fundedBy, amount, fmt.Sprintf("lv%d", seq), at, reverses).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	const tb, cola = "tripbuddy", "sponsor:s_cola"
	add("u1", "earn", "daily", tb, 10, lao(2026, 11, 5, 12), nil)
	add("u1", "earn", "create", tb, 40, lao(2026, 11, 6, 12), nil)
	add("u1", "admin", "admin", tb, 5, lao(2026, 11, 10, 9), nil)
	add("u1", "spend", "", tb, -25, lao(2026, 11, 8, 12), nil)
	add("u1", "refund", "", tb, 5, lao(2026, 11, 9, 12), nil)
	add("u1", "expiry", "", tb, -3, lao(2026, 11, 20, 12), nil)
	add("u1", "admin", "admin", tb, -2, lao(2026, 11, 12, 9), nil)
	colaEarn := add("u2", "earn", "play", cola, 30, lao(2026, 11, 7, 12), nil)
	add("u2", "spend", "", tb, -20, lao(2026, 11, 8, 13), nil)
	// Take-back of 30 with 10 left in the wallet: clamped at 0, the rest written off (money rule 2).
	add("u2", "take_back", "", tb, -10, lao(2026, 11, 25, 12), &colaEarn)
	if _, err := owner.Exec(ctx, `INSERT INTO fraud_write_offs (user_id, source, amount, reason, created_at)
		VALUES ('u2', 'take_back', 20, 'test', $1)`, lao(2026, 11, 25, 12)); err != nil {
		t.Fatal(err)
	}
	add("u2", "earn", "play", cola, 20, time.Date(2026, 11, 30, 23, 30, 0, 0, time.UTC), nil)
	add("u3", "earn", "visit", tb, 7, time.Date(2026, 11, 30, 16, 59, 0, 0, time.UTC), nil)
	for user, balance := range map[string]int{"u1": 30, "u2": 20, "u3": 7} {
		if _, err := owner.Exec(ctx, `INSERT INTO wallets (user_id, balance) VALUES ($1, $2)`, user, balance); err != nil {
			t.Fatal(err)
		}
	}
}

// rows reads a view as key → values; the key is the text columns joined by "|".
func rows(t *testing.T, p *pgxpool.Pool, q string) map[string][]int64 {
	t.Helper()
	r, err := p.Query(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	out := map[string][]int64{}
	for r.Next() {
		vals, err := r.Values()
		if err != nil {
			t.Fatal(err)
		}
		key := ""
		var nums []int64
		for _, v := range vals {
			switch v := v.(type) {
			case int64:
				nums = append(nums, v)
			case time.Time:
				key += v.Format("2006-01") + "|"
			default:
				key += fmt.Sprint(v) + "|"
			}
		}
		if _, dup := out[key]; dup {
			t.Fatalf("%s: two rows for %s", q, key)
		}
		out[key] = nums
	}
	if err := r.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func sameRows(t *testing.T, view string, got, want map[string][]int64) {
	t.Helper()
	for k, w := range want {
		if fmt.Sprint(got[k]) != fmt.Sprint(w) {
			t.Errorf("%s %s = %v, want %v", view, k, got[k], w)
		}
	}
	for k, g := range got {
		if _, ok := want[k]; !ok {
			t.Errorf("%s has an unexpected row %s = %v", view, k, g)
		}
	}
}

func TestLedgerPictureViews(t *testing.T) {
	scratch(t)
	seedPicture(t)

	sameRows(t, "v_points_given_monthly", rows(t, pool,
		`SELECT lao_month, category, funded_by, points_given, entries FROM v_points_given_monthly`),
		map[string][]int64{
			"2026-11|daily|tripbuddy|":     {10, 1},
			"2026-11|create|tripbuddy|":    {40, 1},
			"2026-11|admin|tripbuddy|":     {5, 1},
			"2026-11|play|sponsor:s_cola|": {30, 1},
			"2026-11|visit|tripbuddy|":     {7, 1},  // 23:59 Lao on 30 Nov
			"2026-12|play|sponsor:s_cola|": {20, 1}, // 23:30 UTC on 30 Nov
		})

	// No December row: the boundary earn is not an end total.
	sameRows(t, "v_end_totals_monthly", rows(t, pool,
		`SELECT lao_month, redeemed, refunded, expired, taken_back, admin_debits, written_off FROM v_end_totals_monthly`),
		map[string][]int64{"2026-11|": {45, 5, 3, 10, 2, 20}})

	sameRows(t, "v_sponsor_statement_monthly", rows(t, pool,
		`SELECT lao_month, funded_by, sponsor_id, points_given, points_taken_back FROM v_sponsor_statement_monthly`),
		map[string][]int64{
			"2026-11|sponsor:s_cola|s_cola|": {30, 10},
			"2026-12|sponsor:s_cola|s_cola|": {20, 0},
		})

	picture := map[string][]int64{
		"budget|daily|": {10}, "budget|create|": {40}, "budget|visit|": {7}, "budget|admin|": {5},
		"sponsor|sponsor:s_cola|": {50},
		"wallet|users|":           {57},
		"end|redeemed|":           {45}, "end|expired|": {3}, "end|taken_back|": {10}, "end|admin_debits|": {2},
		"returned|refunded|": {5},
		"loss|written_off|":  {20},
	}
	got := rows(t, pool, `SELECT kind, place, points FROM v_wallet_picture`)
	sameRows(t, "v_wallet_picture", got, picture)
	var in, out, wallet int64
	for k, v := range got {
		switch kind, _, _ := strings.Cut(k, "|"); kind {
		case "budget", "sponsor", "returned":
			in += v[0]
		case "end":
			out += v[0]
		case "wallet":
			wallet = v[0]
		}
	}
	if in-out != wallet {
		t.Errorf("picture does not add up: in %d − out %d ≠ wallets %d", in, out, wallet)
	}

	// The staff API's role reads the picture for the dashboard.
	admin := rolePool(t, "points_admin")
	sameRows(t, "v_wallet_picture as points_admin", rows(t, admin, `SELECT kind, place, points FROM v_wallet_picture`), picture)
}

// The cutover check of the ledger study (S9): for a closed month the views give the report's numbers.
func TestLedgerPictureMatchesTheReport(t *testing.T) {
	scratch(t)
	seedPicture(t)
	ctx := context.Background()
	for _, month := range []time.Time{nov, dec} {
		t0, t1 := earn.LaoMonthBounds(month)
		m, err := pgrepo.New(pool).Movement(ctx, t0, t1)
		if err != nil {
			t.Fatal(err)
		}
		var given, redeemed, refunded, expired, takenBack, adminDebits, writtenOff int64
		if err := pool.QueryRow(ctx, `
			SELECT coalesce((SELECT sum(points_given) FROM v_points_given_monthly WHERE lao_month = $1), 0)::bigint,
			       coalesce(sum(redeemed), 0)::bigint, coalesce(sum(refunded), 0)::bigint, coalesce(sum(expired), 0)::bigint,
			       coalesce(sum(taken_back), 0)::bigint, coalesce(sum(admin_debits), 0)::bigint, coalesce(sum(written_off), 0)::bigint
			FROM v_end_totals_monthly WHERE lao_month = $1`, month).
			Scan(&given, &redeemed, &refunded, &expired, &takenBack, &adminDebits, &writtenOff); err != nil {
			t.Fatal(err)
		}
		report := []int64{m.EarnedDaily + m.EarnedCreate + m.EarnedVisit + m.EarnedPlay + m.EarnedAdmin,
			-m.Spent, m.Refunded, -m.Expired, -m.TakenBack, -m.AdminDebits, m.WrittenOff}
		views := []int64{given, redeemed, refunded, expired, takenBack, adminDebits, writtenOff}
		if fmt.Sprint(views) != fmt.Sprint(report) {
			t.Errorf("%s: views %v, report %v (given, redeemed, refunded, expired, taken back, admin debits, written off)",
				month.Format("2006-01"), views, report)
		}
		if month.Equal(nov) && given != 92 {
			t.Errorf("November given = %d, want 92", given)
		}
	}
}

func rolePool(t *testing.T, role string) *pgxpool.Pool {
	t.Helper()
	ctx := context.Background()
	if _, err := owner.Exec(ctx, fmt.Sprintf("ALTER ROLE %s PASSWORD '%s'", role, role)); err != nil {
		t.Fatal(err)
	}
	p, err := pgxpool.New(ctx, testpg.WithUser(owner.Config().ConnString(), role, role))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

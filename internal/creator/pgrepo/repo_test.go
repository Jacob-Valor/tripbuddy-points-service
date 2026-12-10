package pgrepo_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib" // "pgx" database/sql driver for goose

	"github.com/paperplanehq/tripbuddy-points-service/db"
	"github.com/paperplanehq/tripbuddy-points-service/internal/creator"
	creatorhttp "github.com/paperplanehq/tripbuddy-points-service/internal/creator/handler"
	"github.com/paperplanehq/tripbuddy-points-service/internal/creator/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/testpg"
)

// app writes as points_app (the event port), admin reads as points_admin (the staff API), so the
// tests also prove both roles' grants.
var app, admin *pgxpool.Pool

func TestMain(m *testing.M) {
	os.Exit(testpg.Main(m, func(dsn string) error {
		ctx := context.Background()
		conn, err := sql.Open("pgx", dsn)
		if err != nil {
			return err
		}
		defer func() { _ = conn.Close() }()
		mig, err := db.NewMigrator(conn)
		if err != nil {
			return err
		}
		if _, err := mig.Up(ctx); err != nil {
			return err
		}
		if err := db.ApplyRoles(ctx, conn); err != nil {
			return err
		}
		if _, err := conn.ExecContext(ctx, `ALTER ROLE points_admin PASSWORD 'points_admin'; ALTER ROLE points_app PASSWORD 'points_app'`); err != nil {
			return err
		}
		if app, err = pgxpool.New(ctx, testpg.WithUser(dsn, "points_app", "points_app")); err != nil {
			return err
		}
		admin, err = pgxpool.New(ctx, testpg.WithUser(dsn, "points_admin", "points_admin"))
		return err
	}))
}

var (
	lao    = time.FixedZone("Asia/Vientiane", 7*60*60)
	launch = time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	// now is 10:00 on 10 Jan 2027 in Vientiane: the staff view's "today".
	now = time.Date(2027, 1, 10, 3, 0, 0, 0, time.UTC)
	seq atomic.Int64
)

func user(t *testing.T) string {
	return fmt.Sprintf("u-%s-%d-%d", t.Name(), time.Now().UnixNano(), seq.Add(1))
}

// send stores one snapshot through the event port in its own transaction, as the ledger does.
func send(t *testing.T, userID string, version int64, ready bool, founding, target string, occurred time.Time) bool {
	t.Helper()
	return sendID(t, fmt.Sprintf("%s:v%d", userID, version), userID, version, ready, founding, target, occurred)
}

// sendID is send with its own event id (a second event for an already stored version).
func sendID(t *testing.T, eventID, userID string, version int64, ready bool, founding, target string, occurred time.Time) bool {
	t.Helper()
	data := fmt.Sprintf(`{"user_id":%q,"version":%d,"payout_ready":%t,%s,"target":%s}`, userID, version, ready, founding, target)
	var applied bool
	err := pgx.BeginFunc(context.Background(), app, func(tx pgx.Tx) error {
		var err error
		applied, err = pgrepo.EventsIn(tx, launch, lao).ApplyEligibility(context.Background(),
			eventID, occurred, occurred.Add(time.Second), []byte(data))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return applied
}

const (
	noFounding = `"founding_from":null,"founding_until":null`
	window     = `"founding_from":"2026-12-17","founding_until":"2027-12-16"`
	met        = `{"month":"2026-12","met":true,"followers":240,"followers_target":100,"views_30d":3150,"views_target":1500}`
	notMet     = `{"month":"2026-12","met":false,"followers":40,"followers_target":100,"views_30d":3150,"views_target":1500}`
)

func staffRouter() http.Handler {
	return staffRouterAt(func() time.Time { return now })
}

func staffRouterAt(clock func() time.Time) http.Handler {
	h := creatorhttp.Staff{Creators: creator.NewStaff(pgrepo.New(admin), lao, clock), Log: slog.New(slog.DiscardHandler)}
	r := chi.NewRouter()
	r.Get("/api/v1/admin/creators", h.List)
	r.Get("/api/v1/admin/creators/{user_id}", h.Get)
	return r
}

type envelope struct {
	Success bool            `json:"success"`
	Data    json.RawMessage `json:"data"`
	Error   struct {
		Code string `json:"code"`
	} `json:"error"`
}

type item struct {
	UserID string `json:"user_id"`
	Today  struct {
		Date     string `json:"date"`
		Eligible bool   `json:"eligible"`
		Basis    string `json:"basis"`
		Reason   string `json:"reason"`
	} `json:"today"`
	Version            int64      `json:"version"`
	PayoutReady        bool       `json:"payout_ready"`
	PayoutReadyFirstAt *time.Time `json:"payout_ready_first_at"`
	FoundingFrom       *string    `json:"founding_from"`
	FoundingUntil      *string    `json:"founding_until"`
	Target             *struct {
		Month     string `json:"month"`
		Met       bool   `json:"met"`
		Followers int64  `json:"followers"`
	} `json:"target"`
	History []struct {
		Version     int64     `json:"version"`
		EffectiveOn string    `json:"effective_on"`
		OccurredAt  time.Time `json:"occurred_at"`
		EventID     string    `json:"event_id"`
	} `json:"history"`
}

func get(t *testing.T, path string, out any) (int, string) {
	t.Helper()
	w := httptest.NewRecorder()
	staffRouter().ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	var env envelope
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("%s: %q", path, w.Body)
	}
	if out != nil && w.Code == http.StatusOK {
		if err := json.Unmarshal(env.Data, out); err != nil {
			t.Fatal(err)
		}
	}
	return w.Code, env.Error.Code
}

type seeded struct{ founding, target, none, never string }

// seed: a Founding Creator (payout-ready), a creator who met the target (not ready), one who failed
// it with a met result that only applies tomorrow, and a row EnsureCreator added (version 0).
func seed(t *testing.T) seeded {
	t.Helper()
	s := seeded{founding: user(t), target: user(t), none: user(t), never: user(t)}
	send(t, s.founding, 2, true, window, "null", time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC))
	send(t, s.target, 3, false, noFounding, met, time.Date(2026, 12, 31, 17, 20, 0, 0, time.UTC))
	send(t, s.none, 3, false, noFounding, notMet, time.Date(2026, 12, 31, 17, 20, 0, 0, time.UTC))
	// Occurs 17:30Z on the 10th = 00:30 on the 11th in Vientiane: in force from tomorrow only.
	send(t, s.none, 4, false, noFounding, met, time.Date(2027, 1, 10, 17, 30, 0, 0, time.UTC))
	err := pgx.BeginFunc(context.Background(), app, func(tx pgx.Tx) error {
		return pgrepo.WithTx(tx).EnsureCreator(context.Background(), s.never, now)
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func listed(t *testing.T, query string) map[string]item {
	t.Helper()
	var items []item
	if code, ec := get(t, "/api/v1/admin/creators?limit=200"+query, &items); code != http.StatusOK {
		t.Fatalf("list %s: %d %s", query, code, ec)
	}
	out := map[string]item{}
	for i, it := range items {
		if i > 0 && items[i-1].Version == 0 {
			t.Errorf("version 0 listed")
		}
		out[it.UserID] = it
	}
	return out
}

// TestStaffCreatorsList: only version >= 1, today's status from the snapshot in force today, the
// other fields from the highest version; the basis filter is EligibleOn's rule; payout_ready filter.
func TestStaffCreatorsList(t *testing.T) {
	testpg.DSN(t)
	s := seed(t)
	all := listed(t, "")
	if _, ok := all[s.never]; ok {
		t.Error("a version 0 row is listed")
	}
	f, tg, n := all[s.founding], all[s.target], all[s.none]
	if f.Today.Basis != creator.BasisFounding || !f.Today.Eligible || f.Today.Date != "2027-01-10" || !f.PayoutReady ||
		f.PayoutReadyFirstAt == nil || f.FoundingFrom == nil || *f.FoundingFrom != "2026-12-17" || f.Target != nil {
		t.Errorf("founding = %+v", f)
	}
	if tg.Today.Basis != creator.BasisTarget || !tg.Today.Eligible || tg.PayoutReady || tg.PayoutReadyFirstAt != nil ||
		tg.Target == nil || tg.Target.Month != "2026-12" || tg.Target.Followers != 240 {
		t.Errorf("target = %+v", tg)
	}
	// Today v3 (failed) is in force; v4 (met) applies tomorrow but is the latest shown.
	if n.Today.Basis != creator.BasisNone || n.Today.Eligible || n.Today.Reason != "" || n.Version != 4 || n.Target == nil || !n.Target.Met {
		t.Errorf("none = %+v", n)
	}

	for _, basis := range creator.Bases {
		for id, it := range listed(t, "&basis="+basis) {
			if it.Today.Basis != basis {
				t.Errorf("basis=%s lists %s with today's basis %s", basis, id, it.Today.Basis)
			}
		}
	}
	if _, ok := listed(t, "&basis=founding")[s.founding]; !ok {
		t.Error("founding creator missing from basis=founding")
	}
	if _, ok := listed(t, "&basis=none")[s.none]; !ok {
		t.Error("failed creator missing from basis=none")
	}
	ready := listed(t, "&payout_ready=true")
	if _, ok := ready[s.founding]; !ok {
		t.Error("payout-ready creator missing")
	}
	if _, ok := ready[s.target]; ok {
		t.Error("not payout-ready creator listed under payout_ready=true")
	}
	if _, ok := listed(t, "&payout_ready=false&basis=target")[s.target]; !ok {
		t.Error("target creator missing from payout_ready=false&basis=target")
	}

	// Newest updated_at first.
	var items []item
	get(t, "/api/v1/admin/creators?limit=200", &items)
	order := make([]string, 0, len(items))
	for _, it := range items {
		order = append(order, it.UserID)
	}
	if i, j := slices.Index(order, s.none), slices.Index(order, s.founding); i < 0 || j < 0 || i > j {
		t.Errorf("order: none at %d, founding at %d", i, j)
	}
	var one []item
	if get(t, "/api/v1/admin/creators?limit=1", &one); len(one) != 1 {
		t.Errorf("limit=1 returned %d", len(one))
	}

	for _, q := range []string{"basis=gold", "payout_ready=yes", "payout_ready=1", "limit=ten"} {
		if code, ec := get(t, "/api/v1/admin/creators?"+q, nil); code != http.StatusUnprocessableEntity || ec != "VALIDATION_ERROR" {
			t.Errorf("%s: %d %s", q, code, ec)
		}
	}
}

// TestStaffCreatorDetail: the item plus every snapshot, highest version first; 404 for a user who
// was never a creator (no row, or version 0).
func TestStaffCreatorDetail(t *testing.T) {
	testpg.DSN(t)
	s := seed(t)
	var d item
	if code, ec := get(t, "/api/v1/admin/creators/"+url.PathEscape(s.none), &d); code != http.StatusOK {
		t.Fatalf("detail: %d %s", code, ec)
	}
	if d.Version != 4 || d.Today.Basis != creator.BasisNone || len(d.History) != 2 || d.History[0].Version != 4 || d.History[1].Version != 3 ||
		d.History[0].EffectiveOn != "2027-01-11" || d.History[1].EffectiveOn != "2027-01-01" || d.History[0].EventID != s.none+":v4" {
		t.Errorf("detail = %+v", d)
	}
	for _, id := range []string{s.never, "u-nobody"} {
		if code, ec := get(t, "/api/v1/admin/creators/"+id, nil); code != http.StatusNotFound || ec != "NOT_FOUND" {
			t.Errorf("%s: %d %s", id, code, ec)
		}
	}
}

// TestNoSnapshotInForce: a creator whose only snapshot applies from tomorrow is not_creator today.
func TestNoSnapshotInForce(t *testing.T) {
	testpg.DSN(t)
	u := user(t)
	send(t, u, 1, false, noFounding, met, time.Date(2027, 1, 10, 17, 30, 0, 0, time.UTC))
	var d item
	get(t, "/api/v1/admin/creators/"+url.PathEscape(u), &d)
	if d.Today.Eligible || d.Today.Basis != creator.BasisNone || d.Today.Reason != creator.ReasonNotCreator {
		t.Errorf("today = %+v", d.Today)
	}
	if it, ok := listed(t, "&basis=none")[u]; !ok || it.Today.Reason != creator.ReasonNotCreator {
		t.Errorf("basis=none: %+v (%v)", it, ok)
	}
}

// TestLockCreator: LockCreator finds no row for an unknown user and locks an ensured one.
func TestLockCreator(t *testing.T) {
	testpg.DSN(t)
	u := user(t)
	ctx := context.Background()
	err := pgx.BeginFunc(ctx, app, func(tx pgx.Tx) error {
		r := pgrepo.WithTx(tx)
		if _, ok, err := r.LockCreator(ctx, u); ok || err != nil {
			return fmt.Errorf("lock before ensure: ok %v: %w", ok, err)
		}
		if err := r.EnsureCreator(ctx, u, now); err != nil {
			return err
		}
		if err := r.EnsureCreator(ctx, u, now.Add(time.Hour)); err != nil {
			return err
		}
		row, ok, err := r.LockCreator(ctx, u)
		if !ok || err != nil || row.Version != 0 || row.PayoutReady || row.PayoutReadyFirstAt != nil || !row.UpdatedAt.Equal(now) {
			return fmt.Errorf("locked row = %+v ok %v: %w", row, ok, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func detail(t *testing.T, userID string) item {
	t.Helper()
	var d item
	if code, ec := get(t, "/api/v1/admin/creators/"+url.PathEscape(userID), &d); code != http.StatusOK {
		t.Fatalf("detail: %d %s", code, ec)
	}
	return d
}

// TestPayoutReadyFirstAtNeverMovesLater: a higher version that is payout-ready later than the
// stored first time keeps that first time (ApplyCreator's LEAST, never the newer time).
func TestPayoutReadyFirstAtNeverMovesLater(t *testing.T) {
	testpg.DSN(t)
	u := user(t)
	first := time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)
	send(t, u, 7, true, noFounding, met, first)
	send(t, u, 8, false, noFounding, met, first.Add(24*time.Hour))
	if !send(t, u, 9, true, noFounding, met, first.Add(48*time.Hour)) {
		t.Fatal("v9 was not applied")
	}
	d := detail(t, u)
	if d.Version != 9 || !d.PayoutReady || d.PayoutReadyFirstAt == nil || !d.PayoutReadyFirstAt.Equal(first) {
		t.Errorf("after v9: version %d, payout_ready %v, first at %v, want %v", d.Version, d.PayoutReady, d.PayoutReadyFirstAt, first)
	}
}

// TestRepeatedVersionKeepsPayoutReadyFirstAt: a second event for an already stored version is
// stale even when it says payout-ready earlier; its snapshot is not stored, so it moves nothing.
func TestRepeatedVersionKeepsPayoutReadyFirstAt(t *testing.T) {
	testpg.DSN(t)
	u := user(t)
	first := time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)
	send(t, u, 3, true, noFounding, met, first)
	if sendID(t, u+":v3-again", u, 3, true, noFounding, met, first.Add(-24*time.Hour)) {
		t.Error("a repeated version was applied")
	}
	d := detail(t, u)
	if d.PayoutReadyFirstAt == nil || !d.PayoutReadyFirstAt.Equal(first) || len(d.History) != 1 || d.History[0].EventID != u+":v3" {
		t.Errorf("after repeated v3: first at %v (want %v), history %+v", d.PayoutReadyFirstAt, first, d.History)
	}
}

// TestStaffTodayReadOnceAcrossLaoMidnight: a request whose clock passes Lao midnight after its
// first read still filters, finds the snapshot in force and shows today's status on one day.
func TestStaffTodayReadOnceAcrossLaoMidnight(t *testing.T) {
	testpg.DSN(t)
	u := user(t)
	// The Founding window's last day is 9 Jan 2027.
	send(t, u, 1, false, `"founding_from":"2026-12-17","founding_until":"2027-01-09"`, "null", time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC))
	for _, path := range []string{"/api/v1/admin/creators?limit=200&basis=founding", "/api/v1/admin/creators/" + url.PathEscape(u)} {
		// 23:59:59 on 9 Jan in Vientiane at the first read, 00:00 on 10 Jan at every later one.
		var reads atomic.Int64
		clock := func() time.Time {
			if reads.Add(1) == 1 {
				return time.Date(2027, 1, 9, 16, 59, 59, 0, time.UTC)
			}
			return time.Date(2027, 1, 9, 17, 0, 0, 0, time.UTC)
		}
		w := httptest.NewRecorder()
		staffRouterAt(clock).ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		var env envelope
		if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil || w.Code != http.StatusOK {
			t.Fatalf("%s: %d %q", path, w.Code, w.Body)
		}
		var got []item
		if json.Unmarshal(env.Data, &got) != nil {
			got = make([]item, 1)
			if err := json.Unmarshal(env.Data, &got[0]); err != nil {
				t.Fatal(err)
			}
		}
		i := slices.IndexFunc(got, func(it item) bool { return it.UserID == u })
		if i < 0 {
			t.Fatalf("%s: creator missing", path)
		}
		if td := got[i].Today; td.Date != "2027-01-09" || td.Basis != creator.BasisFounding || !td.Eligible {
			t.Errorf("%s: today = %+v, want founding on 2027-01-09", path, td)
		}
	}
}

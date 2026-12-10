package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	_ "github.com/jackc/pgx/v5/stdlib" // "pgx" database/sql driver for goose

	"github.com/paperplanehq/tripbuddy-points-service/db"
	"github.com/paperplanehq/tripbuddy-points-service/internal/auth/authtest"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/config"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/testpg"
)

func TestMain(m *testing.M) { os.Exit(testpg.Main(m, nil)) }

func adminDB(t *testing.T) string {
	t.Helper()
	return testpg.WithUser(ownerDB(t), "points_admin", "points_admin")
}

// ownerDB is a migrated scratch database with the roles applied; the DSN is the schema owner's.
func ownerDB(t *testing.T) string {
	t.Helper()
	dsn := testpg.ScratchDB(t, "cmd_admin")
	conn, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	m, err := db.NewMigrator(conn)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := m.Up(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.ApplyRoles(ctx, conn); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(ctx, `ALTER ROLE points_admin PASSWORD 'points_admin'`); err != nil {
		t.Fatal(err)
	}
	return dsn
}

type staffKey struct {
	priv ed25519.PrivateKey
	jwks *httptest.Server
}

func newStaffKey(t *testing.T) staffKey {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `{"keys":[{"kty":"OKP","crv":"Ed25519","kid":"2026-11-1","x":%q}]}`, base64.RawURLEncoding.EncodeToString(pub))
	}))
	t.Cleanup(srv.Close)
	return staffKey{priv: priv, jwks: srv}
}

const testIssuer = "https://identity.tripbuddy.test"

// token is a staff token as identity issues it (ID7, ID13), signed in authAge ago.
func (k staffKey) token(t *testing.T, sub string, authAge time.Duration, perms ...string) string {
	t.Helper()
	now := time.Now()
	tok := jwt.NewWithClaims(jwt.SigningMethodEdDSA, jwt.MapClaims{
		"iss": testIssuer, "sub": sub, "type": "access", "aud": []string{"points-dashboard"}, "bp": perms,
		"sid": "sess-" + sub, "amr": []string{"pwd", "totp"}, "auth_time": now.Add(-authAge).Unix(),
		"iat": now.Unix(), "exp": now.Add(15 * time.Minute).Unix(),
	})
	tok.Header["kid"] = "2026-11-1"
	s, err := tok.SignedString(k.priv)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func testAdminConfig(dsn, jwksURL string) config.Admin {
	return config.Admin{DatabaseURL: dsn, DBMaxConns: 2, JWKSURL: jwksURL,
		JWKS:              config.JWKS{Issuer: testIssuer, StaleIfError: 24 * time.Hour},
		ApprovalThreshold: 1000, StaffRequireTOTP: true, StepUpMaxAge: 5 * time.Minute, ShutdownTimeout: 2 * time.Second,
		StaffWritesPerMinute: 10, StaffWriteBurst: 5, StaffReadsPerMinute: 120,
		CreatorRates:      config.CreatorRates{ReelRatePer1000: "5000", ReelFloorPer1000: "3000", PhotoRate: "1.25", PhotoFloor: "0.75", MonthlyCap: 2_000_000},
		DeletionGraceDays: 30, CreatorLaunchDay: time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC),
		Payout: config.Payout{MinimumLAK: 100_000, DeletionMinimumLAK: 20_000, CarryMonths: 6, BuildDay: 21,
			IdentityURL: "http://127.0.0.1:1", IdentitySecret: identitySecret}}
}

const identitySecret = "identity-secret-for-tests-0123456789"

func do(t *testing.T, base, method, path, token, body string) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest(method, base+path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, _ := io.ReadAll(res.Body)
	var env map[string]any
	_ = json.Unmarshal(raw, &env)
	return res.StatusCode, env
}

func TestStaffApproveFlowEndToEnd(t *testing.T) {
	key := newStaffKey(t)
	cfg := testAdminConfig(adminDB(t), key.jwks.URL)
	srv, pool, err := newServer(context.Background(), cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	ts := httptest.NewServer(srv.Handler)
	defer ts.Close()

	a := key.token(t, "staff-a", 0, "bp.read", "bp.adjust", "bp.approve")
	b := key.token(t, "staff-b", 0, "bp.read", "bp.approve")
	bStale := key.token(t, "staff-b", 6*time.Minute, "bp.read", "bp.approve")

	status, env := do(t, ts.URL, http.MethodPost, "/api/v1/admin/adjustments", a, `{"user_id":"u-e2e","amount":2000,"reason":"event prize"}`)
	if status != http.StatusCreated {
		t.Fatalf("create: %d %v", status, env)
	}
	id := env["data"].(map[string]any)["id"].(string)

	if status, env := do(t, ts.URL, http.MethodPost, "/api/v1/admin/adjustments/"+id+"/approve", a, `{}`); status != http.StatusForbidden {
		t.Fatalf("self-approve: %d %v", status, env)
	}
	if status, env := do(t, ts.URL, http.MethodPost, "/api/v1/admin/adjustments/"+id+"/approve", bStale, `{}`); status != http.StatusForbidden ||
		env["error"].(map[string]any)["code"] != "STEP_UP_REQUIRED" {
		t.Fatalf("approve with a 6-minute-old sign-in: %d %v", status, env)
	}
	if status, env := do(t, ts.URL, http.MethodPost, "/api/v1/admin/adjustments/"+id+"/approve", b, `{}`); status != http.StatusOK {
		t.Fatalf("approve: %d %v", status, env)
	}
	status, env = do(t, ts.URL, http.MethodGet, "/api/v1/admin/wallets/u-e2e", b, "")
	data, _ := env["data"].(map[string]any)
	if status != http.StatusOK || data["balance"] != float64(2000) || len(data["entries"].([]any)) != 1 {
		t.Fatalf("wallet: %d %v", status, env)
	}
	if status, env := do(t, ts.URL, http.MethodGet, "/api/v1/admin/alerts", b, ""); status != http.StatusOK {
		t.Fatalf("alerts: %d %v", status, env)
	}
	fin := key.token(t, "staff-f", 0, "bp.report")
	if status, env := do(t, ts.URL, http.MethodGet, "/api/v1/admin/reports", fin, ""); status != http.StatusOK {
		t.Fatalf("reports as points_admin: %d %v", status, env)
	}
	if status, env := do(t, ts.URL, http.MethodPut, "/api/v1/admin/kill-switches/earn.rule.post", b, `{"off":true,"reason":"abuse wave"}`); status != http.StatusForbidden {
		t.Fatalf("switch without permission: %d %v", status, env)
	}

	// The configured write burst reaches the router: a sixth write at once is 429, even if refused.
	x := key.token(t, "staff-x", 0, "bp.read")
	for i := range 5 {
		if status, env := do(t, ts.URL, http.MethodPut, "/api/v1/admin/kill-switches/earn.rule.post", x, `{"off":true,"reason":"abuse wave"}`); status != http.StatusForbidden {
			t.Fatalf("write %d: %d %v", i+1, status, env)
		}
	}
	if status, env := do(t, ts.URL, http.MethodPut, "/api/v1/admin/kill-switches/earn.rule.post", x, `{"off":true,"reason":"abuse wave"}`); status != http.StatusTooManyRequests {
		t.Fatalf("sixth write: %d %v", status, env)
	}
}

// Through the real router, service and database (intent 0022): the requester's Reject of their own
// request is a withdrawal, and a request pending for 72 h answers ADJUSTMENT_EXPIRED and reads as expired.
func TestStaffWithdrawAndExpiryEndToEnd(t *testing.T) {
	key := newStaffKey(t)
	dsn := adminDB(t)
	srv, pool, err := newServer(context.Background(), testAdminConfig(dsn, key.jwks.URL), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	ts := httptest.NewServer(srv.Handler)
	defer ts.Close()
	a := key.token(t, "staff-a", 0, "bp.read", "bp.adjust", "bp.approve")
	b := key.token(t, "staff-b", 0, "bp.read", "bp.approve")

	status, env := do(t, ts.URL, http.MethodPost, "/api/v1/admin/adjustments", a, `{"user_id":"u-e2e","amount":2000,"reason":"event prize"}`)
	if status != http.StatusCreated {
		t.Fatalf("create: %d %v", status, env)
	}
	id := env["data"].(map[string]any)["id"].(string)
	status, env = do(t, ts.URL, http.MethodPost, "/api/v1/admin/adjustments/"+id+"/reject", a, `{"reason":"typo in amount"}`)
	if data, _ := env["data"].(map[string]any); status != http.StatusOK || data["status"] != "withdrawn" || data["decided_by"] != "staff-a" ||
		env["message"] != "Adjustment withdrawn" {
		t.Fatalf("withdraw: %d %v", status, env)
	}
	if status, env := do(t, ts.URL, http.MethodPost, "/api/v1/admin/adjustments/"+id+"/approve", b, `{}`); status != http.StatusConflict ||
		env["error"].(map[string]any)["code"] != "ALREADY_DECIDED" {
		t.Fatalf("approve a withdrawn request: %d %v", status, env)
	}

	conn, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	var old string
	if err := conn.QueryRowContext(context.Background(), `INSERT INTO adjustment_requests (user_id, amount, reason, requested_by, requested_at, needs_approval, status)
		VALUES ('u-e2e', 3000, 'event prize', 'staff-a', now() - interval '73 hours', true, 'pending') RETURNING id`).Scan(&old); err != nil {
		t.Fatal(err)
	}
	if status, env := do(t, ts.URL, http.MethodPost, "/api/v1/admin/adjustments/"+old+"/approve", b, `{}`); status != http.StatusConflict ||
		env["error"].(map[string]any)["code"] != "ADJUSTMENT_EXPIRED" {
		t.Fatalf("approve after 72 h: %d %v", status, env)
	}
	status, env = do(t, ts.URL, http.MethodGet, "/api/v1/admin/adjustments/"+old, b, "")
	if data, _ := env["data"].(map[string]any); status != http.StatusOK || data["status"] != "expired" || data["decided_by"] != "system" {
		t.Fatalf("expired request: %d %v", status, env)
	}
	status, env = do(t, ts.URL, http.MethodGet, "/api/v1/admin/wallets/u-e2e", b, "")
	if data, _ := env["data"].(map[string]any); status != http.StatusOK || data["balance"] != float64(0) {
		t.Fatalf("wallet moved: %d %v", status, env)
	}
}

// The review queue as points_admin (intent 0050): while earn.rule.review is seeded off (00054) an
// approval answers EARN_PAUSED; once on, approving a flagged review pays it (entry, wallet, audit
// row in one transaction); rejecting one pays nothing; a decided review answers 409; nobody decides
// their own review (SELF_ADJUSTMENT).
func TestStaffReviewQueueEndToEnd(t *testing.T) {
	key := newStaffKey(t)
	dsn := adminDB(t)
	owner, err := sql.Open("pgx", strings.Replace(dsn, "points_admin:points_admin@", "points:points@", 1))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = owner.Close() }()
	srv, pool, err := newServer(context.Background(), testAdminConfig(dsn, key.jwks.URL), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	ts := httptest.NewServer(srv.Handler)
	defer ts.Close()

	for id, author := range map[string]string{"r-a": "u-rev", "r-b": "u-rev", "r-c": "staff-o"} {
		if _, err := owner.ExecContext(context.Background(), `INSERT INTO reviews (review_id, user_id, place_id, written_at, action_day,
			stars, text_length, photo_count, video_count, visited, qualified, points, outcome, status, flags, queued_at, event_id)
			VALUES ($1, $2, 'pl-'||$1, now() - interval '1 hour', (now() AT TIME ZONE 'Asia/Vientiane')::date,
			5, 64, 4, 0, true, true, 40, 'held_for_review', 'flagged', '{photo_reused}', now(), 'ev-'||$1)`, id, author); err != nil {
			t.Fatal(err)
		}
	}
	reader := key.token(t, "staff-r", 0, "bp.read")
	mod := key.token(t, "staff-m", 0, "bp.read", "bp.adjust")
	status, env := do(t, ts.URL, http.MethodGet, "/api/v1/admin/reviews?kind=flagged", reader, "")
	if list, _ := env["data"].([]any); status != http.StatusOK || len(list) != 3 {
		t.Fatalf("queue: %d %v", status, env)
	}
	if status, env := do(t, ts.URL, http.MethodPost, "/api/v1/admin/reviews/r-a/approve", reader, `{}`); status != http.StatusForbidden {
		t.Fatalf("approve as reader: %d %v", status, env)
	}
	if status, env := do(t, ts.URL, http.MethodPost, "/api/v1/admin/reviews/r-a/approve", mod, `{}`); status != http.StatusConflict ||
		env["error"].(map[string]any)["code"] != "EARN_PAUSED" {
		t.Fatalf("approve while seeded off: %d %v", status, env)
	}
	if _, err := owner.ExecContext(context.Background(), `UPDATE kill_switches SET off = false WHERE key = 'earn.rule.review'`); err != nil {
		t.Fatal(err)
	}
	self := key.token(t, "staff-o", 0, "bp.read", "bp.adjust")
	for _, op := range []string{"approve", "reject"} {
		if status, env := do(t, ts.URL, http.MethodPost, "/api/v1/admin/reviews/r-c/"+op, self, `{"reason":"my own trip photo"}`); status != http.StatusForbidden ||
			env["error"].(map[string]any)["code"] != "SELF_ADJUSTMENT" {
			t.Fatalf("%s own review: %d %v", op, status, env)
		}
	}
	status, env = do(t, ts.URL, http.MethodPost, "/api/v1/admin/reviews/r-a/approve", mod, `{}`)
	if data, _ := env["data"].(map[string]any); status != http.StatusOK || data["amount"] != float64(40) || data["outcome"] != "awarded" {
		t.Fatalf("approve: %d %v", status, env)
	}
	status, env = do(t, ts.URL, http.MethodPost, "/api/v1/admin/reviews/r-b/reject", mod, `{"reason":"same photo as another trip"}`)
	if data, _ := env["data"].(map[string]any); status != http.StatusOK || data["amount"] != float64(0) {
		t.Fatalf("reject: %d %v", status, env)
	}
	if status, env := do(t, ts.URL, http.MethodPost, "/api/v1/admin/reviews/r-b/approve", mod, `{}`); status != http.StatusConflict ||
		env["error"].(map[string]any)["code"] != "REVIEW_NOT_IN_QUEUE" {
		t.Fatalf("decide twice: %d %v", status, env)
	}
	status, env = do(t, ts.URL, http.MethodGet, "/api/v1/admin/wallets/u-rev", reader, "")
	if data, _ := env["data"].(map[string]any); status != http.StatusOK || data["balance"] != float64(40) || data["locked"] != float64(40) {
		t.Fatalf("wallet: %d %v", status, env)
	}
	var audits int
	if err := owner.QueryRowContext(context.Background(), `SELECT count(*) FROM audit_log WHERE subject_type = 'review' AND actor = 'staff-m'`).Scan(&audits); err != nil || audits != 2 {
		t.Fatalf("audit rows %d %v", audits, err)
	}
}

func TestAdminFailsWithoutDatabase(t *testing.T) {
	cfg := testAdminConfig("postgres://nobody@127.0.0.1:1/none?connect_timeout=1", "http://127.0.0.1:1/jwks")
	cfg.DBMaxConns = 1
	if _, _, err := newServer(context.Background(), cfg, slog.New(slog.DiscardHandler)); err == nil {
		t.Fatal("started without a database")
	}
}

// run serves the staff API until its context ends (SIGTERM), then stops cleanly and closes the pool.
func TestRunServesUntilCancel(t *testing.T) {
	cfg := testAdminConfig(adminDB(t), "http://127.0.0.1:1/jwks")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Port = ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- run(ctx, cfg, slog.New(slog.DiscardHandler)) }()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if res, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/healthz", cfg.Port)); err == nil {
			_ = res.Body.Close()
			if res.StatusCode == http.StatusOK {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("admin never answered /healthz")
		}
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run after cancel: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("run did not stop after cancel")
	}
}

// Through the real router, service and database (intent 0045): a dispute is recorded, answered and
// corrected by a second person with step-up; a reader cannot write; the creator cash list and the
// dispute detail show the result.
func TestCreatorDisputeEndToEnd(t *testing.T) {
	key := newStaffKey(t)
	srv, pool, err := newServer(context.Background(), testAdminConfig(adminDB(t), key.jwks.URL), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	ts := httptest.NewServer(srv.Handler)
	defer ts.Close()

	a := key.token(t, "staff-a", 0, "bp.read", "bp.adjust")
	b := key.token(t, "staff-b", 0, "bp.read", "bp.approve")
	bStale := key.token(t, "staff-b", 6*time.Minute, "bp.read", "bp.approve")
	r := key.token(t, "staff-r", 0, "bp.read")
	month := time.Now().In(time.FixedZone("ICT", 7*3600)).AddDate(0, -1, 0).Format("2006-01")
	received := time.Now().Add(-time.Minute).Format(time.RFC3339)
	body := `{"user_id":"c-e2e","period_month":"` + month + `","channel":"whatsapp","received_at":"` + received + `","summary":"views are missing"}`

	if status, env := do(t, ts.URL, http.MethodPost, "/api/v1/admin/creator-disputes", r, body); status != http.StatusForbidden {
		t.Fatalf("reader recorded a dispute: %d %v", status, env)
	}
	status, env := do(t, ts.URL, http.MethodPost, "/api/v1/admin/creator-disputes", a, body)
	if status != http.StatusCreated {
		t.Fatalf("open: %d %v", status, env)
	}
	id := env["data"].(map[string]any)["id"].(string)
	if status, env := do(t, ts.URL, http.MethodPost, "/api/v1/admin/creator-disputes/"+id+"/answered", a, ``); status != http.StatusOK {
		t.Fatalf("answered: %d %v", status, env)
	}
	status, env = do(t, ts.URL, http.MethodPost, "/api/v1/admin/adjustments", a,
		`{"user_id":"c-e2e","amount":50000,"reason":"recounted the views","target":"creator_cash","creator_kind":"adjustment","dispute_id":"`+id+`"}`)
	if status != http.StatusCreated || env["data"].(map[string]any)["status"] != "pending" {
		t.Fatalf("correction: %d %v", status, env)
	}
	req := env["data"].(map[string]any)["id"].(string)
	if status, env := do(t, ts.URL, http.MethodPost, "/api/v1/admin/adjustments/"+req+"/approve", bStale, `{}`); status != http.StatusForbidden ||
		env["error"].(map[string]any)["code"] != "STEP_UP_REQUIRED" {
		t.Fatalf("approve without step-up: %d %v", status, env)
	}
	if status, env := do(t, ts.URL, http.MethodPost, "/api/v1/admin/adjustments/"+req+"/approve", b, `{}`); status != http.StatusOK {
		t.Fatalf("approve: %d %v", status, env)
	}
	status, env = do(t, ts.URL, http.MethodGet, "/api/v1/admin/creator-disputes/"+id, r, "")
	data, _ := env["data"].(map[string]any)
	if status != http.StatusOK || data["status"] != "corrected" || data["pay_by"] == nil || data["statement"].(map[string]any)["owed_lak"] != float64(50000) {
		t.Fatalf("detail: %d %v", status, env)
	}
	status, env = do(t, ts.URL, http.MethodGet, "/api/v1/admin/adjustments?target=creator_cash&user_id=c-e2e", r, "")
	if list, _ := env["data"].([]any); status != http.StatusOK || len(list) != 1 || list[0].(map[string]any)["dispute_id"] != id {
		t.Fatalf("creator cash list: %d %v", status, env)
	}
	if status, env := do(t, ts.URL, http.MethodGet, "/api/v1/admin/creator-disputes?overdue=true&status=open", r, ""); status != http.StatusOK {
		t.Fatalf("overdue list: %d %v", status, env)
	}
	if status, env := do(t, ts.URL, http.MethodPost, "/api/v1/admin/creator-disputes/"+id+"/no-change", a, `{"reason":"statement is right"}`); status != http.StatusConflict ||
		env["error"].(map[string]any)["code"] != "DISPUTE_CLOSED" {
		t.Fatalf("no change on a corrected dispute: %d %v", status, env)
	}

	// Corrections of a creator cash row written around the staff API (migration 00065). A wallet
	// entry is not a creator cash row reconcile lists, so naming it is refused. staff-c has its own
	// write budget (STAFF_WRITE_BURST).
	c := key.token(t, "staff-c", 0, "bp.read", "bp.adjust")
	status, env = do(t, ts.URL, http.MethodPost, "/api/v1/admin/adjustments", c, `{"user_id":"c-e2e","amount":5,"reason":"event prize"}`)
	if status != http.StatusCreated || env["data"].(map[string]any)["entry_id"] == nil {
		t.Fatalf("wallet adjustment: %d %v", status, env)
	}
	walletEntry := strconv.Itoa(int(env["data"].(map[string]any)["entry_id"].(float64)))
	fix := func(entry string) (int, map[string]any) {
		return do(t, ts.URL, http.MethodPost, "/api/v1/admin/adjustments", c,
			`{"user_id":"c-e2e","amount":-9000,"reason":"reverses the row written by hand","target":"creator_cash","creator_kind":"fraud_deduction","corrects_entry_id":`+entry+`}`)
	}
	if status, env := fix(walletEntry); status != http.StatusUnprocessableEntity || env["error"].(map[string]any)["code"] != "VALIDATION_ERROR" {
		t.Fatalf("correction naming a wallet entry: %d %v", status, env)
	}
	var bad int64
	if err := pool.QueryRow(context.Background(), `INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, approval_id, reason, created_by, created_at)
		VALUES ('c-e2e', 'adjustment', 9000, 'adjustment:hand', 'hand', 'written by hand', 'someone', now()) RETURNING id`).Scan(&bad); err != nil {
		t.Fatal(err)
	}
	status, env = fix(strconv.FormatInt(bad, 10))
	if status != http.StatusCreated || env["data"].(map[string]any)["corrects_entry_id"] != float64(bad) {
		t.Fatalf("correction: %d %v", status, env)
	}
	req = env["data"].(map[string]any)["id"].(string)
	status, env = do(t, ts.URL, http.MethodPost, "/api/v1/admin/adjustments/"+req+"/approve", b, `{}`)
	if data, _ := env["data"].(map[string]any); status != http.StatusOK || data["status"] != "approved" || data["corrects_entry_id"] != float64(bad) {
		t.Fatalf("approve the correction: %d %v", status, env)
	}
	if status, env := fix(strconv.FormatInt(bad, 10)); status != http.StatusUnprocessableEntity {
		t.Fatalf("correction of a corrected row: %d %v", status, env)
	}
}

// identityServer is identity's payout-account lookup: it checks the signature with
// IDENTITY_SECRET (the recipe re-implemented by authtest) and answers an account for accounts.
func identityServer(t *testing.T, accounts ...string) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ts, _ := strconv.ParseInt(r.Header.Get("X-Timestamp"), 10, 64)
		if r.Header.Get("X-Signature") != authtest.Sign(identitySecret, r.Method, r.URL.RequestURI(), ts, r.Header.Get("X-Nonce"), nil) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		user := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/internal/v1/creators/"), "/payout-account")
		if !slices.Contains(accounts, user) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = fmt.Fprintf(w, `{"success":true,"data":{"bank":"BCEL","account_name":"Noy","account_number":"010000987654","verified_at":"2026-12-01T00:00:00Z"}}`)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// Through the real router, service, identity client and database (intent 0043): a payout clerk
// builds the monthly batch, the clerk cannot approve it, a second person with bp.approve does; the
// clerk downloads the file and records the transfer, which pays the creator's owed cash to 0.
func TestPayoutBatchEndToEnd(t *testing.T) {
	key := newStaffKey(t)
	owner := ownerDB(t)
	cfg := testAdminConfig(testpg.WithUser(owner, "points_admin", "points_admin"), key.jwks.URL)
	cfg.Payout.IdentityURL = identityServer(t, "c-paid").URL
	srv, pool, err := newServer(context.Background(), cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	ts := httptest.NewServer(srv.Handler)
	defer ts.Close()

	seed, err := sql.Open("pgx", owner)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = seed.Close() }()
	for _, q := range []string{
		`INSERT INTO creator_month_closes (period_month, budget_lak, cap_lak, reel_rate_lak, reel_floor_lak, photo_rate_lak, photo_floor_lak,
			floor_ratio_num, floor_ratio_den, full_lak, capped_lak, cut_lak, held_lak, final_lak, factor_num, factor_den, started_at, finished_at)
			VALUES ('2026-10-01', 1, 1, 5, 3, 1.25, 0.75, 3, 5, 0, 0, 0, 0, 0, 1, 1, now(), now())`,
		`INSERT INTO creators (user_id, version, payout_ready, payout_ready_first_at, updated_at) VALUES
			('c-paid', 1, true, '2026-10-02T00:00:00Z', now()), ('c-noacct', 1, true, '2026-10-02T00:00:00Z', now())`,
		`INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, period_month, created_by, created_at) VALUES
			('c-paid', 'month_close', 180000, 'month_close:c-paid:2026-10', '2026-10-01', 'system', now()),
			('c-noacct', 'month_close', 250000, 'month_close:c-noacct:2026-10', '2026-10-01', 'system', now())`,
	} {
		if _, err := seed.Exec(q); err != nil {
			t.Fatal(err)
		}
	}

	clerk := key.token(t, "staff-a", 0, "bp.payout")
	approver := key.token(t, "staff-b", 0, "bp.payout", "bp.approve")
	status, env := do(t, ts.URL, http.MethodGet, "/api/v1/admin/payouts/candidates?month=2026-10&kind=monthly", clerk, "")
	data, _ := env["data"].(map[string]any)
	if status != http.StatusOK || data["total_lak"] != float64(180000) || len(data["left_out"].([]any)) != 1 ||
		data["left_out"].([]any)[0].(map[string]any)["reason"] != "no_bank_account" {
		t.Fatalf("candidates: %d %v", status, env)
	}
	status, env = do(t, ts.URL, http.MethodPost, "/api/v1/admin/payouts", clerk, `{"month":"2026-10","kind":"monthly"}`)
	if status != http.StatusCreated {
		t.Fatalf("build: %d %v", status, env)
	}
	batch := env["data"].(map[string]any)
	id := batch["id"].(string)
	line := batch["lines"].([]any)[0].(map[string]any)
	if line["user_id"] != "c-paid" || line["account_last4"] != "7654" || line["gross_lak"] != float64(180000) {
		t.Fatalf("line: %v", line)
	}
	if status, env := do(t, ts.URL, http.MethodPost, "/api/v1/admin/payouts/"+id+"/approve", clerk, `{"expected_total_lak":180000}`); status != http.StatusForbidden {
		t.Fatalf("clerk approved: %d %v", status, env)
	}
	status, env = do(t, ts.URL, http.MethodPost, "/api/v1/admin/payouts/"+id+"/approve", approver, `{"expected_total_lak":180000}`)
	if status != http.StatusOK || env["data"].(map[string]any)["approved_total_lak"] != float64(180000) {
		t.Fatalf("approve: %d %v", status, env)
	}
	status, env = do(t, ts.URL, http.MethodGet, "/api/v1/admin/payouts?status=approved", clerk, "")
	if list, _ := env["data"].([]any); status != http.StatusOK || len(list) != 1 {
		t.Fatalf("list: %d %v", status, env)
	}

	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/admin/payouts/"+id+"/export.csv", nil)
	req.Header.Set("Authorization", "Bearer "+clerk)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	file, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK || !strings.Contains(string(file), ",c-paid,BCEL,Noy,010000987654,180000,0,180000,") {
		t.Fatalf("export: %d %s", res.StatusCode, file)
	}
	status, env = do(t, ts.URL, http.MethodPost, "/api/v1/admin/payouts/"+id+"/lines/c-paid/paid", clerk, `{"bank_reference":"BCEL-FT-001"}`)
	if status != http.StatusOK || env["data"].(map[string]any)["status"] != "paid" {
		t.Fatalf("record: %d %v", status, env)
	}
	var owed int64
	if err := seed.QueryRow(`SELECT sum(amount_lak) FROM creator_earnings WHERE user_id = 'c-paid'`).Scan(&owed); err != nil || owed != 0 {
		t.Fatalf("owed after the payout row: %d %v", owed, err)
	}
	status, env = do(t, ts.URL, http.MethodGet, "/api/v1/admin/payouts/"+id, clerk, "")
	if b, _ := env["data"].(map[string]any); status != http.StatusOK || b["status"] != "closed" || len(b["exports"].([]any)) != 1 {
		t.Fatalf("closed batch: %d %v", status, env)
	}
}

// Holds through the real router, service and database as points_admin (intent 0043 req. 13): a
// clerk whose sign-in is old places and releases a fraud hold (no step-up), a points approver
// without bp.payout cannot; the held list shows the hold and the creators waiting for the identity
// check; a held creator is left out of the batch and joins it once released; cancelling needs an
// approved fraud_deduction of the same creator.
func TestPayoutHoldsEndToEnd(t *testing.T) {
	key := newStaffKey(t)
	owner := ownerDB(t)
	cfg := testAdminConfig(testpg.WithUser(owner, "points_admin", "points_admin"), key.jwks.URL)
	cfg.Payout.IdentityURL = identityServer(t, "c-held").URL
	cfg.StaffWriteBurst = 10 // one clerk writes seven times in a row
	srv, pool, err := newServer(context.Background(), cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	ts := httptest.NewServer(srv.Handler)
	defer ts.Close()

	seed, err := sql.Open("pgx", owner)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = seed.Close() }()
	var request string
	for _, q := range []string{
		`INSERT INTO creator_month_closes (period_month, budget_lak, cap_lak, reel_rate_lak, reel_floor_lak, photo_rate_lak, photo_floor_lak,
			floor_ratio_num, floor_ratio_den, full_lak, capped_lak, cut_lak, held_lak, final_lak, factor_num, factor_den, started_at, finished_at)
			VALUES ('2026-10-01', 1, 1, 5, 3, 1.25, 0.75, 3, 5, 0, 0, 0, 0, 0, 1, 1, now(), now())`,
		`INSERT INTO creators (user_id, version, payout_ready, payout_ready_first_at, updated_at) VALUES
			('c-held', 1, true, '2026-10-02T00:00:00Z', now()), ('c-wait', 1, false, NULL, now())`,
		`INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, period_month, created_by, created_at) VALUES
			('c-held', 'month_close', 180000, 'month_close:c-held:2026-10', '2026-10-01', 'system', now()),
			('c-wait', 'month_close', 120000, 'month_close:c-wait:2026-10', '2026-10-01', 'system', '2026-11-01T02:00:00Z'),
			('c-norow', 'month_close', 300000, 'month_close:c-norow:2026-10', '2026-10-01', 'system', now())`,
		`INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, approval_id, reason, created_by, created_at) VALUES
			('c-wait', 'fraud_deduction', -5000, 'fraud_deduction:c-wait', 'r', 'fake views found', 'staff-b', now())`,
	} {
		if _, err := seed.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err := seed.QueryRow(`INSERT INTO adjustment_requests (user_id, amount, reason, requested_by, requested_at, needs_approval, status,
		decided_by, decided_at, target, creator_kind, creator_entry_id)
		SELECT 'c-wait', -5000, 'fake views found', 'staff-c', now(), true, 'approved', 'staff-b', now(), 'creator_cash', 'fraud_deduction', id
		FROM creator_earnings WHERE idempotency_key = 'fraud_deduction:c-wait' RETURNING id`).Scan(&request); err != nil {
		t.Fatal(err)
	}

	clerk := key.token(t, "staff-a", time.Hour, "bp.payout")
	if status, env := do(t, ts.URL, http.MethodGet, "/api/v1/admin/payouts/holds", key.token(t, "staff-r", 0, "bp.read", "bp.approve"), ""); status != http.StatusForbidden {
		t.Fatalf("points approver read holds: %d %v", status, env)
	}
	if status, env := do(t, ts.URL, http.MethodPost, "/api/v1/admin/payouts/holds", clerk, `{"user_id":"c-typo","reason":"fake views"}`); status != http.StatusNotFound ||
		env["error"].(map[string]any)["code"] != "CREATOR_NOT_FOUND" {
		t.Fatalf("hold on an unknown user: %d %v", status, env)
	}
	status, env := do(t, ts.URL, http.MethodPost, "/api/v1/admin/payouts/holds", clerk, `{"user_id":"c-held","reason":"fake views from one phone"}`)
	if status != http.StatusCreated || env["data"].(map[string]any)["kind"] != "fraud_review" {
		t.Fatalf("place hold: %d %v", status, env)
	}
	hold := env["data"].(map[string]any)["id"].(string)
	if status, env := do(t, ts.URL, http.MethodPost, "/api/v1/admin/payouts/holds", clerk, `{"user_id":"c-wait","reason":"fake views again"}`); status != http.StatusCreated {
		t.Fatalf("place hold c-wait: %d %v", status, env)
	}

	status, env = do(t, ts.URL, http.MethodGet, "/api/v1/admin/payouts/holds", clerk, "")
	list, _ := env["data"].(map[string]any)
	waiting, _ := list["waiting"].(map[string]any)
	if status != http.StatusOK || len(list["holds"].([]any)) != 2 || waiting["period_month"] != "2026-10" || waiting["total_lak"] != float64(415000) {
		t.Fatalf("held list: %d %v", status, env)
	}
	got := []string{}
	for _, c := range waiting["creators"].([]any) {
		c := c.(map[string]any)
		got = append(got, fmt.Sprintf("%s %v %v", c["user_id"], c["owed_lak"], c["owed_since"]))
	}
	if want := []string{"c-norow 300000 2026-10-01", "c-wait 115000 2026-10-01"}; !slices.Equal(got, want) {
		t.Errorf("waiting = %q, want %q", got, want)
	}

	status, env = do(t, ts.URL, http.MethodGet, "/api/v1/admin/payouts/candidates?month=2026-10&kind=monthly", clerk, "")
	if left := env["data"].(map[string]any)["left_out"].([]any); status != http.StatusOK || !slices.ContainsFunc(left, func(l any) bool {
		return l.(map[string]any)["user_id"] == "c-held" && l.(map[string]any)["reason"] == "held"
	}) {
		t.Fatalf("candidates with the hold: %d %v", status, env)
	}
	release := "/api/v1/admin/payouts/holds/" + hold + "/release"
	if status, env := do(t, ts.URL, http.MethodPost, release, clerk, `{"outcome":"cancelled","reason":"fraud confirmed","request_id":"`+request+`"}`); status != http.StatusConflict ||
		env["error"].(map[string]any)["code"] != "DEDUCTION_NOT_APPROVED" {
		t.Fatalf("cancel with another creator's deduction: %d %v", status, env)
	}
	status, env = do(t, ts.URL, http.MethodPost, release, clerk, `{"outcome":"released","reason":"views checked, real"}`)
	if status != http.StatusOK || env["data"].(map[string]any)["outcome"] != "released" || env["data"].(map[string]any)["released_by"] != "staff-a" {
		t.Fatalf("release: %d %v", status, env)
	}
	if status, env := do(t, ts.URL, http.MethodPost, release, clerk, `{"outcome":"released","reason":"views checked, real"}`); status != http.StatusConflict ||
		env["error"].(map[string]any)["code"] != "HOLD_RELEASED" {
		t.Fatalf("second release: %d %v", status, env)
	}
	status, env = do(t, ts.URL, http.MethodGet, "/api/v1/admin/payouts/candidates?month=2026-10&kind=monthly", clerk, "")
	if lines := env["data"].(map[string]any)["lines"].([]any); status != http.StatusOK || len(lines) != 1 ||
		lines[0].(map[string]any)["user_id"] != "c-held" || lines[0].(map[string]any)["released_hold_id"] != hold {
		t.Fatalf("candidates after the release: %d %v", status, env)
	}

	var waitHold string
	if err := seed.QueryRow(`SELECT id FROM creator_payout_holds WHERE user_id = 'c-wait'`).Scan(&waitHold); err != nil {
		t.Fatal(err)
	}
	status, env = do(t, ts.URL, http.MethodPost, "/api/v1/admin/payouts/holds/"+waitHold+"/release", clerk,
		`{"outcome":"cancelled","reason":"fraud confirmed","request_id":"`+request+`"}`)
	if status != http.StatusOK || env["data"].(map[string]any)["outcome"] != "cancelled" || env["data"].(map[string]any)["request_id"] != request {
		t.Fatalf("cancel: %d %v", status, env)
	}
	rows, err := seed.Query(`SELECT action FROM audit_log WHERE subject_type = 'payout_hold' AND subject_id IN ($1, $2) ORDER BY id`, hold, waitHold)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var actions []string
	for rows.Next() {
		var a string
		if err := rows.Scan(&a); err != nil {
			t.Fatal(err)
		}
		actions = append(actions, a)
	}
	if want := []string{"payout_hold.placed", "payout_hold.placed", "payout_hold.released", "payout_hold.released"}; !slices.Equal(actions, want) {
		t.Errorf("audit = %v, want %v", actions, want)
	}
}

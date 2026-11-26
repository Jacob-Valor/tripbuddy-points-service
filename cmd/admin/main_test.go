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
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	_ "github.com/jackc/pgx/v5/stdlib" // "pgx" database/sql driver for goose

	"github.com/paperplanehq/tripbuddy-points-service/db"
	"github.com/paperplanehq/tripbuddy-points-service/internal/config"
	"github.com/paperplanehq/tripbuddy-points-service/internal/testpg"
)

func TestMain(m *testing.M) { os.Exit(testpg.Main(m, nil)) }

func adminDB(t *testing.T) string {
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
	return testpg.WithUser(dsn, "points_admin", "points_admin")
}

type staffKey struct {
	priv ed25519.PrivateKey
	jwks *httptest.Server
}

func newStaffKey(t *testing.T) staffKey {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `{"keys":[{"kty":"OKP","crv":"Ed25519","kid":"k1","x":%q}]}`, base64.RawURLEncoding.EncodeToString(pub))
	}))
	t.Cleanup(srv.Close)
	return staffKey{priv: priv, jwks: srv}
}

func (k staffKey) token(t *testing.T, sub string, perms ...string) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodEdDSA, jwt.MapClaims{
		"sub": sub, "type": "access", "aud": []string{"points-dashboard"}, "bp": perms,
		"exp": time.Now().Add(15 * time.Minute).Unix(),
	})
	tok.Header["kid"] = "k1"
	s, err := tok.SignedString(k.priv)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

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
	cfg := config.Admin{DatabaseURL: adminDB(t), DBMaxConns: 2, JWKSURL: key.jwks.URL, ApprovalThreshold: 1000, ShutdownTimeout: 2 * time.Second,
		StaffWritesPerMinute: 10, StaffWriteBurst: 5, StaffReadsPerMinute: 120}
	srv, pool, err := newServer(context.Background(), cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	ts := httptest.NewServer(srv.Handler)
	defer ts.Close()

	a := key.token(t, "staff-a", "bp.read", "bp.adjust", "bp.approve")
	b := key.token(t, "staff-b", "bp.read", "bp.approve")

	status, env := do(t, ts.URL, http.MethodPost, "/api/v1/admin/adjustments", a, `{"user_id":"u-e2e","amount":2000,"reason":"event prize"}`)
	if status != http.StatusCreated {
		t.Fatalf("create: %d %v", status, env)
	}
	id := env["data"].(map[string]any)["id"].(string)

	if status, env := do(t, ts.URL, http.MethodPost, "/api/v1/admin/adjustments/"+id+"/approve", a, `{}`); status != http.StatusForbidden {
		t.Fatalf("self-approve: %d %v", status, env)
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
	fin := key.token(t, "staff-f", "bp.report")
	if status, env := do(t, ts.URL, http.MethodGet, "/api/v1/admin/reports", fin, ""); status != http.StatusOK {
		t.Fatalf("reports as points_admin: %d %v", status, env)
	}
	if status, env := do(t, ts.URL, http.MethodPut, "/api/v1/admin/kill-switches/earn.rule.post", b, `{"off":true,"reason":"abuse wave"}`); status != http.StatusForbidden {
		t.Fatalf("switch without permission: %d %v", status, env)
	}

	// The configured write burst reaches the router: a sixth write at once is 429, even if refused.
	x := key.token(t, "staff-x", "bp.read")
	for i := range 5 {
		if status, env := do(t, ts.URL, http.MethodPut, "/api/v1/admin/kill-switches/earn.rule.post", x, `{"off":true,"reason":"abuse wave"}`); status != http.StatusForbidden {
			t.Fatalf("write %d: %d %v", i+1, status, env)
		}
	}
	if status, env := do(t, ts.URL, http.MethodPut, "/api/v1/admin/kill-switches/earn.rule.post", x, `{"off":true,"reason":"abuse wave"}`); status != http.StatusTooManyRequests {
		t.Fatalf("sixth write: %d %v", status, env)
	}
}

func TestAdminFailsWithoutDatabase(t *testing.T) {
	cfg := config.Admin{DatabaseURL: "postgres://nobody@127.0.0.1:1/none?connect_timeout=1", DBMaxConns: 1, JWKSURL: "http://127.0.0.1:1/jwks"}
	if _, _, err := newServer(context.Background(), cfg, slog.New(slog.DiscardHandler)); err == nil {
		t.Fatal("started without a database")
	}
}

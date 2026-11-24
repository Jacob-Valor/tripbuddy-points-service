package authn_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/authn"
)

type testKey struct {
	kid  string
	priv ed25519.PrivateKey
	pub  ed25519.PublicKey
}

func newKey(t *testing.T, kid string) testKey {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return testKey{kid: kid, priv: priv, pub: pub}
}

// jwksServer serves the keys currently in its set and counts fetches.
type jwksServer struct {
	mu      sync.Mutex
	keys    []testKey
	fetches atomic.Int32
	srv     *httptest.Server
}

func newJWKSServer(t *testing.T, keys ...testKey) *jwksServer {
	s := &jwksServer{keys: keys}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		s.fetches.Add(1)
		s.mu.Lock()
		defer s.mu.Unlock()
		type jwk struct {
			Kty string `json:"kty"`
			Crv string `json:"crv"`
			Kid string `json:"kid"`
			X   string `json:"x"`
		}
		out := struct {
			Keys []jwk `json:"keys"`
		}{}
		for _, k := range s.keys {
			out.Keys = append(out.Keys, jwk{"OKP", "Ed25519", k.kid, base64.RawURLEncoding.EncodeToString(k.pub)})
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *jwksServer) set(keys ...testKey) {
	s.mu.Lock()
	s.keys = keys
	s.mu.Unlock()
}

var t0 = time.Date(2026, 11, 23, 3, 0, 0, 0, time.UTC)

func signEdDSA(t *testing.T, k testKey, claims jwt.MapClaims) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodEdDSA, claims)
	tok.Header["kid"] = k.kid
	s, err := tok.SignedString(k.priv)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func staffClaims(sub string) jwt.MapClaims {
	return jwt.MapClaims{"sub": sub, "type": "access", "aud": []string{"points-dashboard"},
		"bp": []string{"bp.read", "bp.adjust"}, "exp": t0.Add(15 * time.Minute).Unix()}
}

func newKeySet(s *jwksServer, clock *time.Time) *authn.KeySet {
	ks := authn.NewKeySet(s.srv.URL, slog.New(slog.DiscardHandler))
	ks.Now = func() time.Time { return *clock }
	return ks
}

func TestVerifyEdDSAToken(t *testing.T) {
	k := newKey(t, "k1")
	clock := t0
	ks := newKeySet(newJWKSServer(t, k), &clock)

	c, err := ks.Verify(context.Background(), signEdDSA(t, k, staffClaims("staff-1")))
	if err != nil {
		t.Fatal(err)
	}
	if c.Subject != "staff-1" || len(c.Audience) != 1 || c.Audience[0] != "points-dashboard" {
		t.Errorf("claims = %+v", c)
	}
	if !c.ExpiresAt.Equal(t0.Add(15 * time.Minute)) {
		t.Errorf("exp = %v", c.ExpiresAt)
	}
}

func TestPermissionsClaimParsed(t *testing.T) {
	k := newKey(t, "k1")
	clock := t0
	ks := newKeySet(newJWKSServer(t, k), &clock)
	c, err := ks.Verify(context.Background(), signEdDSA(t, k, staffClaims("staff-1")))
	if err != nil {
		t.Fatal(err)
	}
	if !c.Has("bp.adjust") || c.Has("bp.approve") {
		t.Errorf("permissions = %v", c.Permissions)
	}
}

func TestEdDSARejects(t *testing.T) {
	k := newKey(t, "k1")
	other := newKey(t, "k1") // same kid, different key: a forgery
	clock := t0
	ks := newKeySet(newJWKSServer(t, k), &clock)

	hs := jwt.NewWithClaims(jwt.SigningMethodHS256, staffClaims("staff-1"))
	hs.Header["kid"] = "k1"
	hsRaw, _ := hs.SignedString([]byte("0123456789abcdef0123456789abcdef"))

	refresh := staffClaims("staff-1")
	refresh["type"] = "refresh"
	expired := staffClaims("staff-1")
	expired["exp"] = t0.Add(-time.Second).Unix()
	noExp := staffClaims("staff-1")
	delete(noExp, "exp")

	tests := []struct {
		name string
		raw  string
		want error
	}{
		{"HS256 when JWKS is configured", hsRaw, authn.ErrInvalid},
		{"wrong key", signEdDSA(t, other, staffClaims("staff-1")), authn.ErrInvalid},
		{"refresh token", signEdDSA(t, k, refresh), authn.ErrWrongType},
		{"expired", signEdDSA(t, k, expired), authn.ErrExpired},
		{"no exp", signEdDSA(t, k, noExp), authn.ErrInvalid},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ks.Verify(context.Background(), tc.raw); !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestRotationTwoKeys(t *testing.T) {
	k1, k2 := newKey(t, "k1"), newKey(t, "k2")
	clock := t0
	srv := newJWKSServer(t, k1, k2)
	ks := newKeySet(srv, &clock)
	for _, k := range []testKey{k1, k2} {
		if _, err := ks.Verify(context.Background(), signEdDSA(t, k, staffClaims("s"))); err != nil {
			t.Fatalf("%s during rotation: %v", k.kid, err)
		}
	}
	// k1 retired: once the cache is older than KeySetMaxAge, tokens signed with it stop working.
	srv.set(k2)
	clock = t0.Add(authn.KeySetMaxAge + time.Second)
	claims := staffClaims("s")
	claims["exp"] = clock.Add(time.Minute).Unix()
	if _, err := ks.Verify(context.Background(), signEdDSA(t, k1, claims)); !errors.Is(err, authn.ErrInvalid) {
		t.Errorf("retired key accepted: %v", err)
	}
}

func TestUnknownKidRefetchIsRateLimited(t *testing.T) {
	k1 := newKey(t, "k1")
	clock := t0
	srv := newJWKSServer(t, k1)
	ks := newKeySet(srv, &clock)
	if _, err := ks.Verify(context.Background(), signEdDSA(t, k1, staffClaims("s"))); err != nil {
		t.Fatal(err)
	}
	stranger := newKey(t, "unknown")
	for range 20 {
		_, _ = ks.Verify(context.Background(), signEdDSA(t, stranger, staffClaims("s")))
	}
	if n := srv.fetches.Load(); n != 1 {
		t.Fatalf("fetches = %d, want 1 inside the refetch interval", n)
	}

	// A new key published later is picked up by one refetch once the interval has passed.
	k3 := newKey(t, "k3")
	srv.set(k1, k3)
	clock = t0.Add(authn.KeySetMinRefetch + time.Second)
	claims := staffClaims("s")
	claims["exp"] = clock.Add(time.Minute).Unix()
	if _, err := ks.Verify(context.Background(), signEdDSA(t, k3, claims)); err != nil {
		t.Fatalf("new kid after interval: %v", err)
	}
	if n := srv.fetches.Load(); n != 2 {
		t.Errorf("fetches = %d, want 2", n)
	}
}

// A failed JWKS fetch used to surface only as invalid tokens: it is logged, once per attempt.
func TestFetchFailureIsLogged(t *testing.T) {
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) }))
	defer down.Close()
	var buf bytes.Buffer
	clock := t0
	ks := authn.NewKeySet(down.URL, slog.New(slog.NewTextHandler(&buf, nil)))
	ks.Now = func() time.Time { return clock }
	k := newKey(t, "k1")
	for range 5 {
		if _, err := ks.Verify(context.Background(), signEdDSA(t, k, staffClaims("s"))); !errors.Is(err, authn.ErrInvalid) {
			t.Fatalf("err = %v", err)
		}
	}
	if got := strings.Count(buf.String(), "jwks refresh failed"); got != 1 || !strings.Contains(buf.String(), "status 500") {
		t.Errorf("log has %d refresh failures, want 1 (refetch is rate limited):\n%s", got, buf.String())
	}
}

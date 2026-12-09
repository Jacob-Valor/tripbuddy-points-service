package auth_test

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
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/auth"
)

const issuer = "https://identity.tripbuddy.test"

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

type jwksServer struct {
	mu      sync.Mutex
	keys    []testKey
	down    atomic.Bool // answers 503 while set
	fetches atomic.Int32
	slow    atomic.Bool // while set, each answer waits until release is closed
	release chan struct{}
	srv     *httptest.Server
}

func newJWKSServer(t *testing.T, keys ...testKey) *jwksServer {
	s := &jwksServer{keys: keys, release: make(chan struct{})}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		s.fetches.Add(1)
		if s.slow.Load() {
			<-s.release
		}
		if s.down.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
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
	return jwt.MapClaims{"iss": issuer, "sub": sub, "type": "access", "aud": []string{"points-dashboard"},
		"bp": []string{"bp.read", "bp.adjust"}, "iat": t0.Unix(), "exp": t0.Add(15 * time.Minute).Unix()}
}

// validUntil is staffClaims with exp moved to the given time (for tests that move the clock).
func validUntil(sub string, exp time.Time) jwt.MapClaims {
	c := staffClaims(sub)
	c["exp"] = exp.Unix()
	return c
}

func newKeySet(s *jwksServer, clock *time.Time) *auth.KeySet {
	ks := auth.NewKeySet(s.srv.URL, issuer, 24*time.Hour, slog.New(slog.DiscardHandler))
	ks.Now = func() time.Time { return *clock }
	return ks
}

func TestVerifyEdDSAToken(t *testing.T) {
	k := newKey(t, "2026-11-1")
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
	k := newKey(t, "2026-11-1")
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

// sid, amr, auth_time (ID7, ID13) and app_sub are read; a claim this service does not know is ignored.
func TestSessionClaimsParsedUnknownIgnored(t *testing.T) {
	k := newKey(t, "2026-11-1")
	clock := t0
	ks := newKeySet(newJWKSServer(t, k), &clock)
	claims := staffClaims("staff-1")
	claims["sid"] = "sess-1"
	claims["amr"] = []string{"pwd", "totp"}
	claims["auth_time"] = t0.Add(-2 * time.Minute).Unix()
	claims["app_sub"] = "user-42"
	claims["class"] = "vendor"
	claims["perms"] = []string{"pay.refund"}
	c, err := ks.Verify(context.Background(), signEdDSA(t, k, claims))
	if err != nil {
		t.Fatal(err)
	}
	if c.SessionID != "sess-1" || !slices.Equal(c.AMR, []string{"pwd", "totp"}) || !c.HasAMR("totp") ||
		!c.AuthTime.Equal(t0.Add(-2*time.Minute)) || c.AppUser != "user-42" {
		t.Errorf("claims = %+v", c)
	}

	plain, err := ks.Verify(context.Background(), signEdDSA(t, k, staffClaims("staff-1")))
	if err != nil {
		t.Fatal(err)
	}
	if plain.SessionID != "" || plain.AMR != nil || !plain.AuthTime.IsZero() || plain.AppUser != "" {
		t.Errorf("absent claims = %+v", plain)
	}
}

func TestEdDSARejects(t *testing.T) {
	k := newKey(t, "2026-11-1")
	other := newKey(t, "2026-11-1") // same kid, different key: a forgery
	clock := t0
	ks := newKeySet(newJWKSServer(t, k), &clock)

	hs := jwt.NewWithClaims(jwt.SigningMethodHS256, staffClaims("staff-1"))
	hs.Header["kid"] = "2026-11-1"
	hsRaw, _ := hs.SignedString([]byte("0123456789abcdef0123456789abcdef"))

	refresh := staffClaims("staff-1")
	refresh["type"] = "refresh"
	expired := staffClaims("staff-1")
	expired["exp"] = t0.Add(-time.Minute).Unix()
	noExp := staffClaims("staff-1")
	delete(noExp, "exp")
	wrongIss := staffClaims("staff-1")
	wrongIss["iss"] = "https://api.tripbuddy.test"
	noIss := staffClaims("staff-1")
	delete(noIss, "iss")
	future := staffClaims("staff-1")
	future["iat"] = t0.Add(time.Minute).Unix()

	tests := []struct {
		name string
		raw  string
		want error
	}{
		{"HS256 when JWKS is configured", hsRaw, auth.ErrInvalid},
		{"wrong key", signEdDSA(t, other, staffClaims("staff-1")), auth.ErrInvalid},
		{"refresh token", signEdDSA(t, k, refresh), auth.ErrWrongType},
		{"expired", signEdDSA(t, k, expired), auth.ErrExpired},
		{"no exp", signEdDSA(t, k, noExp), auth.ErrInvalid},
		{"wrong iss", signEdDSA(t, k, wrongIss), auth.ErrInvalid},
		{"no iss", signEdDSA(t, k, noIss), auth.ErrInvalid},
		{"issued in the future past the leeway", signEdDSA(t, k, future), auth.ErrInvalid},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ks.Verify(context.Background(), tc.raw); !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

// Clocks drift between identity and this service: 30 s either way is accepted (ID7).
func TestExpiryLeeway(t *testing.T) {
	k := newKey(t, "2026-11-1")
	clock := t0
	ks := newKeySet(newJWKSServer(t, k), &clock)
	if _, err := ks.Verify(context.Background(), signEdDSA(t, k, validUntil("s", t0.Add(-20*time.Second)))); err != nil {
		t.Errorf("20 s expired: %v", err)
	}
	if _, err := ks.Verify(context.Background(), signEdDSA(t, k, validUntil("s", t0.Add(-40*time.Second)))); !errors.Is(err, auth.ErrExpired) {
		t.Errorf("40 s expired: err = %v, want %v", err, auth.ErrExpired)
	}
}

// A kid that is not YYYY-MM-<n> is refused before the cache: no fetch, so forged kids cost nothing.
func TestMalformedKidRefusedWithoutFetch(t *testing.T) {
	k := newKey(t, "2026-11-1")
	clock := t0
	srv := newJWKSServer(t, k)
	ks := newKeySet(srv, &clock)
	for _, kid := range []string{"", "k1", "2026-11", "2026-11-x", "26-11-1", "2026-11-1/../x", "2026-11-1\n"} {
		forged := k
		forged.kid = kid
		if _, err := ks.Verify(context.Background(), signEdDSA(t, forged, staffClaims("s"))); !errors.Is(err, auth.ErrInvalid) {
			t.Errorf("kid %q: err = %v", kid, err)
		}
	}
	if n := srv.fetches.Load(); n != 0 {
		t.Errorf("fetches = %d, want 0", n)
	}
}

func TestRotationTwoKeys(t *testing.T) {
	k1, k2 := newKey(t, "2026-11-1"), newKey(t, "2026-11-2")
	clock := t0
	srv := newJWKSServer(t, k1, k2)
	ks := newKeySet(srv, &clock)
	for _, k := range []testKey{k1, k2} {
		if _, err := ks.Verify(context.Background(), signEdDSA(t, k, staffClaims("s"))); err != nil {
			t.Fatalf("%s during rotation: %v", k.kid, err)
		}
	}
	// k1 retired: the next successful fetch after KeySetMaxAge drops it at once.
	srv.set(k2)
	clock = t0.Add(auth.KeySetMaxAge + time.Second)
	if _, err := ks.Verify(context.Background(), signEdDSA(t, k1, validUntil("s", clock.Add(time.Minute)))); !errors.Is(err, auth.ErrInvalid) {
		t.Errorf("retired key accepted: %v", err)
	}
}

// Stale-if-error (ID6): while identity cannot be reached, the last good keys keep working for
// 24 h after they were fetched, and not after.
func TestStaleIfErrorKeepsLastGoodKeys(t *testing.T) {
	k := newKey(t, "2026-11-1")
	clock := t0
	srv := newJWKSServer(t, k)
	ks := newKeySet(srv, &clock)
	if _, err := ks.Verify(context.Background(), signEdDSA(t, k, staffClaims("s"))); err != nil {
		t.Fatal(err)
	}
	srv.down.Store(true)

	clock = t0.Add(23 * time.Hour)
	if _, err := ks.Verify(context.Background(), signEdDSA(t, k, validUntil("s", clock.Add(time.Minute)))); err != nil {
		t.Errorf("23 h after the last good fetch: %v", err)
	}
	if n := srv.fetches.Load(); n != 2 {
		t.Errorf("fetches = %d, want 2 (the failed refresh was tried)", n)
	}

	clock = t0.Add(25 * time.Hour)
	if _, err := ks.Verify(context.Background(), signEdDSA(t, k, validUntil("s", clock.Add(time.Minute)))); !errors.Is(err, auth.ErrInvalid) {
		t.Errorf("25 h after the last good fetch: err = %v, want %v", err, auth.ErrInvalid)
	}

	// Back up: one fetch restores the keys.
	srv.down.Store(false)
	clock = clock.Add(auth.KeySetMinRefetch)
	if _, err := ks.Verify(context.Background(), signEdDSA(t, k, validUntil("s", clock.Add(time.Minute)))); err != nil {
		t.Errorf("after recovery: %v", err)
	}
}

func TestUnknownKidRefetchIsRateLimited(t *testing.T) {
	k1 := newKey(t, "2026-11-1")
	clock := t0
	srv := newJWKSServer(t, k1)
	ks := newKeySet(srv, &clock)
	if _, err := ks.Verify(context.Background(), signEdDSA(t, k1, staffClaims("s"))); err != nil {
		t.Fatal(err)
	}
	stranger := newKey(t, "2026-11-9")
	for range 20 {
		_, _ = ks.Verify(context.Background(), signEdDSA(t, stranger, staffClaims("s")))
	}
	if n := srv.fetches.Load(); n != 1 {
		t.Fatalf("fetches = %d, want 1 inside the refetch interval", n)
	}

	// A new key published later is picked up by one refetch once the interval has passed.
	k3 := newKey(t, "2026-12-1")
	srv.set(k1, k3)
	clock = t0.Add(auth.KeySetMinRefetch + time.Second)
	if _, err := ks.Verify(context.Background(), signEdDSA(t, k3, validUntil("s", clock.Add(time.Minute)))); err != nil {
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
	ks := auth.NewKeySet(down.URL, issuer, 24*time.Hour, slog.New(slog.NewTextHandler(&buf, nil)))
	ks.Now = func() time.Time { return clock }
	k := newKey(t, "2026-11-1")
	for range 5 {
		if _, err := ks.Verify(context.Background(), signEdDSA(t, k, staffClaims("s"))); !errors.Is(err, auth.ErrInvalid) {
			t.Fatalf("err = %v", err)
		}
	}
	if got := strings.Count(buf.String(), "jwks refresh failed"); got != 1 || !strings.Contains(buf.String(), "status 500") {
		t.Errorf("log has %d refresh failures, want 1 (refetch is rate limited):\n%s", got, buf.String())
	}
}

// waitFetches waits until the JWKS server has been asked n times.
func waitFetches(t *testing.T, s *jwksServer, n int32) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); s.fetches.Load() < n; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("JWKS fetched %d times, want %d", s.fetches.Load(), n)
		}
	}
}

// The download runs outside the lock: while identity is slow to answer a refresh, a token signed
// by a key already held verifies at once instead of queueing behind the download.
func TestSlowRefreshDoesNotBlockKnownKeys(t *testing.T) {
	k := newKey(t, "2026-11-1")
	s := newJWKSServer(t, k)
	defer close(s.release)
	clock := t0
	ks := newKeySet(s, &clock)
	tok := signEdDSA(t, k, staffClaims("s"))
	if _, err := ks.Verify(context.Background(), tok); err != nil {
		t.Fatal(err)
	}

	s.slow.Store(true)
	clock = t0.Add(auth.KeySetMaxAge) // keys are due for a refresh; the token is still valid
	go func() { _, _ = ks.Verify(context.Background(), tok) }()
	waitFetches(t, s, 2)

	done := make(chan error, 1)
	go func() { _, err := ks.Verify(context.Background(), tok); done <- err }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("known key during a slow refresh: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Verify waited for the slow JWKS download")
	}
}

// With no keys yet, a second request waits for the download already running instead of refusing a
// valid token; both pass and the set is fetched once.
func TestColdStartWaitsForFetchInFlight(t *testing.T) {
	k := newKey(t, "2026-11-1")
	s := newJWKSServer(t, k)
	s.slow.Store(true)
	clock := t0
	ks := newKeySet(s, &clock)
	tok := signEdDSA(t, k, staffClaims("s"))

	errs := make(chan error, 2)
	verify := func() { _, err := ks.Verify(context.Background(), tok); errs <- err }
	go verify()
	waitFetches(t, s, 1)
	go verify()
	select {
	case err := <-errs:
		t.Fatalf("a request returned (%v) before the keys arrived", err)
	case <-time.After(100 * time.Millisecond):
	}
	close(s.release)
	for range 2 {
		if err := <-errs; err != nil {
			t.Errorf("cold start: %v", err)
		}
	}
	if n := s.fetches.Load(); n != 1 {
		t.Errorf("JWKS fetched %d times, want 1", n)
	}
}

// Waiters share the download, so it must not die with the request that started it: a client that
// hangs up mid-fetch leaves the others with fresh keys, not a refusal and a minute of refetch backoff.
func TestCancelledStarterDoesNotFailWaiters(t *testing.T) {
	k := newKey(t, "2026-11-1")
	s := newJWKSServer(t, k)
	s.slow.Store(true)
	clock := t0
	ks := newKeySet(s, &clock)
	tok := signEdDSA(t, k, staffClaims("s"))

	starter, hangUp := context.WithCancel(context.Background())
	go func() { _, _ = ks.Verify(starter, tok) }()
	waitFetches(t, s, 1)
	waiter := make(chan error, 1)
	go func() { _, err := ks.Verify(context.Background(), tok); waiter <- err }()
	time.Sleep(50 * time.Millisecond) // let the waiter block on the download in flight
	hangUp()
	time.Sleep(50 * time.Millisecond)
	close(s.release)
	if err := <-waiter; err != nil {
		t.Fatalf("waiter after the starter hung up: %v", err)
	}
}

// An unreachable identity or a body that is not a key set refuses the token (logged), never panics
// or trusts an empty set as valid.
func TestFetchErrorsRefuse(t *testing.T) {
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	garbage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>")) }))
	defer garbage.Close()
	k := newKey(t, "2026-11-1")
	for url, wantLog := range map[string]string{closed.URL: "jwks fetch:", garbage.URL: "jwks decode:"} {
		var buf bytes.Buffer
		ks := auth.NewKeySet(url, issuer, 24*time.Hour, slog.New(slog.NewTextHandler(&buf, nil)))
		ks.Now = func() time.Time { return t0 }
		if _, err := ks.Verify(context.Background(), signEdDSA(t, k, staffClaims("s"))); !errors.Is(err, auth.ErrInvalid) {
			t.Errorf("%s: err = %v", wantLog, err)
		}
		if !strings.Contains(buf.String(), wantLog) {
			t.Errorf("log lacks %q:\n%s", wantLog, buf.String())
		}
	}
}

// Keys of another type, curve or size in the set are skipped, even when their x holds a real Ed25519
// key; the EdDSA key beside them still verifies.
func TestOtherKeyTypesSkipped(t *testing.T) {
	good, rsa, x25519, short, noKid := newKey(t, "2026-11-1"), newKey(t, "2026-11-2"), newKey(t, "2026-11-3"), newKey(t, "2026-11-4"), newKey(t, "2026-11-5")
	x := func(k testKey) string { return base64.RawURLEncoding.EncodeToString(k.pub) }
	doc := `{"keys":[
		{"kty":"RSA","kid":"2026-11-2","n":"AQAB","e":"AQAB","x":"` + x(rsa) + `"},
		{"kty":"OKP","crv":"X25519","kid":"2026-11-3","x":"` + x(x25519) + `"},
		{"kty":"OKP","crv":"Ed25519","kid":"2026-11-4","x":"` + x(short)[:20] + `"},
		{"kty":"OKP","crv":"Ed25519","kid":"2026-11-6","x":"not base64!"},
		{"kty":"OKP","crv":"Ed25519","x":"` + x(noKid) + `"},
		{"kty":"OKP","crv":"Ed25519","kid":"2026-11-1","x":"` + x(good) + `"}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(doc)) }))
	defer srv.Close()
	ks := auth.NewKeySet(srv.URL, issuer, 24*time.Hour, slog.New(slog.DiscardHandler))
	ks.Now = func() time.Time { return t0 }
	if _, err := ks.Verify(context.Background(), signEdDSA(t, good, staffClaims("s"))); err != nil {
		t.Fatalf("Ed25519 key beside others: %v", err)
	}
	for _, k := range []testKey{rsa, x25519, short} {
		if _, err := ks.Verify(context.Background(), signEdDSA(t, k, staffClaims("s"))); !errors.Is(err, auth.ErrInvalid) {
			t.Errorf("kid %s accepted: %v", k.kid, err)
		}
	}
}

// A request whose caller has gone while it waits for the download in flight returns at once,
// refused, instead of holding on until identity answers.
func TestCancelledWaiterReturnsBeforeFetch(t *testing.T) {
	k := newKey(t, "2026-11-1")
	s := newJWKSServer(t, k)
	s.slow.Store(true)
	defer close(s.release)
	clock := t0
	ks := newKeySet(s, &clock)
	tok := signEdDSA(t, k, staffClaims("s"))
	go func() { _, _ = ks.Verify(context.Background(), tok) }()
	waitFetches(t, s, 1)
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ks.Verify(gone, tok); !errors.Is(err, auth.ErrInvalid) {
		t.Errorf("cancelled waiter: %v", err)
	}
}

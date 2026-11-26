package authn_test

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/authn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/authn/authntest"
)

const secret = "jwt-secret-0123456789abcdef0123456789"

func sign(t *testing.T, method jwt.SigningMethod, key any, claims jwt.MapClaims) string {
	t.Helper()
	s, err := jwt.NewWithClaims(method, claims).SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestHS256Verify(t *testing.T) {
	exp := time.Now().Add(time.Hour).Unix()
	valid := jwt.MapClaims{"sub": "user-1", "type": "access", "exp": exp}
	hs := func(c jwt.MapClaims) string { return sign(t, jwt.SigningMethodHS256, []byte(secret), c) }
	with := func(k string, v any) jwt.MapClaims {
		c := jwt.MapClaims{}
		for kk, vv := range valid {
			c[kk] = vv
		}
		if v == nil {
			delete(c, k)
		} else {
			c[k] = v
		}
		return c
	}

	if c, err := authn.HS256(secret).Verify(context.Background(), hs(valid)); err != nil || c.Subject != "user-1" {
		t.Fatalf("valid token: %+v %v", c, err)
	}

	tests := []struct {
		name   string
		secret string
		tok    string
		want   error
	}{
		{"empty secret never verifies", "", hs(valid), authn.ErrInvalid},
		{"other secret", secret, sign(t, jwt.SigningMethodHS256, []byte("other-secret"), valid), authn.ErrInvalid},
		{"HS512", secret, sign(t, jwt.SigningMethodHS512, []byte(secret), valid), authn.ErrInvalid},
		{"expired", secret, hs(with("exp", time.Now().Add(-time.Second).Unix())), authn.ErrExpired},
		{"no exp", secret, hs(with("exp", nil)), authn.ErrInvalid},
		{"refresh", secret, hs(with("type", "refresh")), authn.ErrWrongType},
		{"no type", secret, hs(with("type", nil)), authn.ErrWrongType},
		{"no sub", secret, hs(with("sub", nil)), authn.ErrInvalid},
		{"numeric sub", secret, hs(with("sub", 42)), authn.ErrInvalid},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := authn.HS256(tc.secret).Verify(context.Background(), tc.tok); !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

const (
	vectorSecret = "points-vector-secret-0123456789abcdef" //nolint:gosec // test fixture
	vectorTS     = 1_800_000_000
)

var vectorNow = time.Unix(vectorTS, 0)

// nonces is an in-memory authn.Nonces: the real one is pgnonces on request_nonces.
type nonces map[[2]string]time.Time

func (n nonces) Use(_ context.Context, caller, nonce string, expires time.Time) (bool, error) {
	if _, seen := n[[2]string{caller, nonce}]; seen {
		return false, nil
	}
	n[[2]string{caller, nonce}] = expires
	return true, nil
}

func verifier(caller, secret string, n authn.Nonces, now time.Time) *authn.Verifier {
	return authn.NewVerifier(caller, secret, n, func() time.Time { return now })
}

func signed(method, target, nonce, body string, ts int64) authn.Signed {
	return authn.Signed{Method: method, Path: target, Timestamp: strconv.FormatInt(ts, 10), Nonce: nonce, Body: []byte(body),
		Signature: authntest.Sign(vectorSecret, method, target, ts, nonce, []byte(body))}
}

// TestSignatureVectors pins the recipe shared with payments, identity and the backend signer. The
// expected values were computed with openssl (docs/events.md §7):
//
//	printf '<METHOD>\n<target>\n<ts>\n<nonce>\n%s' "$(printf '%s' "$body" | openssl dgst -sha256 -hex | sed 's/^.* //')" |
//	  openssl dgst -sha256 -hmac "$secret" -hex
func TestSignatureVectors(t *testing.T) {
	tests := []struct {
		method, target, nonce, body, want string
	}{
		{"PUT", "/internal/v1/kill-switches/earn.rule.post", "nonce-0001", `{"off":true,"reason":"abuse wave","actor_id":"admin-1"}`,
			"sha256=4f41745d3829e65d24c4706f0f8386a0f64ff6b07c7bd1152f78a16e75ac275b"},
		{"GET", "/internal/v1/feed?after=10&limit=50", "nonce-0002", "",
			"sha256=9b5ed011969fd5ed5e18095b7396b4ed9efaea889e56ab9ced811f206857b2e7"},
	}
	for _, tc := range tests {
		s := signed(tc.method, tc.target, tc.nonce, tc.body, vectorTS)
		if s.Signature != tc.want {
			t.Errorf("%s %s: signature %s, want %s", tc.method, tc.target, s.Signature, tc.want)
		}
		s.Signature = tc.want
		if err := verifier("admin", vectorSecret, nonces{}, vectorNow).Verify(context.Background(), s); err != nil {
			t.Errorf("%s %s: verify vector: %v", tc.method, tc.target, err)
		}
	}
}

// TestSignatureBindsRequest: every signed part changed after signing is refused, so a captured call
// cannot be moved to another method, route or query.
func TestSignatureBindsRequest(t *testing.T) {
	s := signed("GET", "/internal/v1/feed?after=10", "n1", "", vectorTS)
	for name, mutate := range map[string]func(*authn.Signed){
		"method":    func(s *authn.Signed) { s.Method = "PUT" },
		"path":      func(s *authn.Signed) { s.Path = "/internal/v1/kill-switches?after=10" },
		"query":     func(s *authn.Signed) { s.Path = "/internal/v1/feed?after=0" },
		"body":      func(s *authn.Signed) { s.Body = []byte("x") },
		"nonce":     func(s *authn.Signed) { s.Nonce = "n2" },
		"timestamp": func(s *authn.Signed) { s.Timestamp = strconv.FormatInt(vectorTS+1, 10) },
	} {
		c := s
		mutate(&c)
		if err := verifier("events", vectorSecret, nonces{}, vectorNow).Verify(context.Background(), c); !errors.Is(err, authn.ErrBadSignature) {
			t.Errorf("%s changed: err = %v", name, err)
		}
	}
	if err := verifier("events", vectorSecret, nonces{}, vectorNow).Verify(context.Background(), s); err != nil {
		t.Errorf("unchanged: %v", err)
	}
}

func TestSignatureRejects(t *testing.T) {
	ok := signed("POST", "/internal/v1/events", "n1", `{"event_id":"e1"}`, vectorTS)
	// Edges of the window are accepted.
	for _, skew := range []time.Duration{authn.MaxClockSkew, -authn.MaxClockSkew} {
		if err := verifier("events", vectorSecret, nonces{}, vectorNow.Add(skew)).Verify(context.Background(), ok); err != nil {
			t.Errorf("skew %s: %v", skew, err)
		}
	}
	with := func(mutate func(*authn.Signed)) authn.Signed {
		c := ok
		mutate(&c)
		return c
	}
	tests := []struct {
		name   string
		secret string
		s      authn.Signed
		at     time.Time
		want   error
	}{
		{"empty secret", "", ok, vectorNow, authn.ErrBadSignature},
		{"other secret", "other-secret-0123456789abcdef0123456", ok, vectorNow, authn.ErrBadSignature},
		{"no prefix", vectorSecret, with(func(s *authn.Signed) { s.Signature = strings.TrimPrefix(s.Signature, "sha256=") }), vectorNow, authn.ErrBadSignature},
		{"not hex", vectorSecret, with(func(s *authn.Signed) { s.Signature = "sha256=zz" }), vectorNow, authn.ErrBadSignature},
		{"no nonce", vectorSecret, signed("POST", "/internal/v1/events", "", "{}", vectorTS), vectorNow, authn.ErrBadSignature},
		{"nonce over 128", vectorSecret, signed("POST", "/internal/v1/events", strings.Repeat("n", 129), "{}", vectorTS), vectorNow, authn.ErrBadSignature},
		{"too old", vectorSecret, ok, vectorNow.Add(authn.MaxClockSkew + time.Second), authn.ErrStaleTimestamp},
		{"too far ahead", vectorSecret, ok, vectorNow.Add(-authn.MaxClockSkew - time.Second), authn.ErrStaleTimestamp},
		{"missing timestamp", vectorSecret, with(func(s *authn.Signed) { s.Timestamp = "" }), vectorNow, authn.ErrStaleTimestamp},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := verifier("events", tc.secret, nonces{}, tc.at).Verify(context.Background(), tc.s); !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

// TestNonceSingleUsePerCaller: a replay is refused; the same nonce under another caller is a
// different nonce; a refused request does not burn its nonce; a store failure is not a 401.
func TestNonceSingleUsePerCaller(t *testing.T) {
	store := nonces{}
	s := signed("POST", "/internal/v1/events", "n-once", `{}`, vectorTS)
	forged := s
	forged.Body = []byte(`{"x":1}`)
	if err := verifier("events", vectorSecret, store, vectorNow).Verify(context.Background(), forged); !errors.Is(err, authn.ErrBadSignature) {
		t.Fatalf("forged: %v", err)
	}
	if err := verifier("events", vectorSecret, store, vectorNow).Verify(context.Background(), s); err != nil {
		t.Fatalf("first use after a refused one: %v", err)
	}
	if exp := store[[2]string{"events", "n-once"}]; !exp.Equal(vectorNow.Add(authn.NonceTTL)) {
		t.Errorf("expires = %s, want now + %s", exp, authn.NonceTTL)
	}
	if err := verifier("events", vectorSecret, store, vectorNow).Verify(context.Background(), s); !errors.Is(err, authn.ErrReplayed) {
		t.Errorf("replay: err = %v", err)
	}
	if err := verifier("admin", vectorSecret, store, vectorNow).Verify(context.Background(), s); err != nil {
		t.Errorf("same nonce, other caller: %v", err)
	}
	down := errors.New("db down")
	if err := verifier("events", vectorSecret, failing{down}, vectorNow).Verify(context.Background(), s); !errors.Is(err, down) {
		t.Errorf("store failure: err = %v", err)
	}
}

type failing struct{ err error }

func (f failing) Use(context.Context, string, string, time.Time) (bool, error) { return false, f.err }

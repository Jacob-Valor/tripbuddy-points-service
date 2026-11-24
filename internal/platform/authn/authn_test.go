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
		{"none", secret, sign(t, jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, valid), authn.ErrInvalid},
		{"malformed", secret, "a.b.c", authn.ErrInvalid},
		{"expired", secret, hs(with("exp", time.Now().Add(-time.Second).Unix())), authn.ErrExpired},
		{"no exp", secret, hs(with("exp", nil)), authn.ErrInvalid},
		{"refresh", secret, hs(with("type", "refresh")), authn.ErrWrongType},
		{"email verification", secret, hs(with("type", "email_verification")), authn.ErrWrongType},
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

func TestEventSignature(t *testing.T) {
	const evSecret = "events-secret-0123456789abcdef012345"
	now := time.Unix(1_800_000_000, 0)
	body := []byte(`{"event_id":"e1"}`)
	ts := strconv.FormatInt(now.Unix(), 10)
	sig := authn.SignRequest(evSecret, now.Unix(), body)
	if !strings.HasPrefix(sig, "sha256=") || len(sig) != len("sha256=")+64 {
		t.Fatalf("signature format: %q", sig)
	}
	if err := authn.VerifyRequest(evSecret, ts, sig, body, now); err != nil {
		t.Fatalf("valid signature: %v", err)
	}
	// Edges of the window are accepted.
	for _, skew := range []time.Duration{authn.MaxClockSkew, -authn.MaxClockSkew} {
		if err := authn.VerifyRequest(evSecret, ts, sig, body, now.Add(skew)); err != nil {
			t.Errorf("skew %s: %v", skew, err)
		}
	}

	tests := []struct {
		name            string
		secret, ts, sig string
		body            []byte
		at              time.Time
		want            error
	}{
		{"empty secret", "", ts, sig, body, now, authn.ErrBadSignature},
		{"other secret", "other", ts, sig, body, now, authn.ErrBadSignature},
		{"body changed", evSecret, ts, sig, []byte(`{"event_id":"e2"}`), now, authn.ErrBadSignature},
		{"timestamp changed", evSecret, strconv.FormatInt(now.Unix()+1, 10), sig, body, now, authn.ErrBadSignature},
		{"no prefix", evSecret, ts, strings.TrimPrefix(sig, "sha256="), body, now, authn.ErrBadSignature},
		{"not hex", evSecret, ts, "sha256=zz", body, now, authn.ErrBadSignature},
		{"missing signature", evSecret, ts, "", body, now, authn.ErrBadSignature},
		{"too old", evSecret, ts, sig, body, now.Add(authn.MaxClockSkew + time.Second), authn.ErrStaleTimestamp},
		{"too far ahead", evSecret, ts, sig, body, now.Add(-authn.MaxClockSkew - time.Second), authn.ErrStaleTimestamp},
		{"missing timestamp", evSecret, "", sig, body, now, authn.ErrStaleTimestamp},
		{"non-numeric timestamp", evSecret, "yesterday", sig, body, now, authn.ErrStaleTimestamp},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := authn.VerifyRequest(tc.secret, tc.ts, tc.sig, tc.body, tc.at); !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

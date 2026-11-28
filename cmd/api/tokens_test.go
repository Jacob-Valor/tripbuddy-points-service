package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/config"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/authn"
)

func TestRejectsHS256WhenJWKSConfigured(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	jwks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `{"keys":[{"kty":"OKP","crv":"Ed25519","kid":"2026-11-1","x":%q}]}`, base64.RawURLEncoding.EncodeToString(pub))
	}))
	defer jwks.Close()
	// Today's backend HS256 token: no iss, sid, amr or auth_time.
	claims := jwt.MapClaims{"sub": "u1", "type": "access", "exp": time.Now().Add(time.Minute).Unix()}

	cfg := testConfig("")
	cfg.JWKSURL = jwks.URL
	cfg.JWKS = config.JWKS{Issuer: "https://identity.tripbuddy.test", StaleIfError: 24 * time.Hour}
	v := tokenVerifier(cfg, quiet)

	hs, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(cfg.JWTSecret))
	if _, err := v.Verify(context.Background(), hs); !errors.Is(err, authn.ErrInvalid) {
		t.Errorf("HS256 token with JWKS configured: err = %v", err)
	}
	ed := func(iss string) string {
		c := jwt.MapClaims{"iss": iss}
		maps.Copy(c, claims)
		tok := jwt.NewWithClaims(jwt.SigningMethodEdDSA, c)
		tok.Header["kid"] = "2026-11-1"
		raw, _ := tok.SignedString(priv)
		return raw
	}
	if c, err := v.Verify(context.Background(), ed(cfg.JWKS.Issuer)); err != nil || c.Subject != "u1" {
		t.Errorf("EdDSA token: %+v %v", c, err)
	}
	if _, err := v.Verify(context.Background(), ed("https://evil.example")); !errors.Is(err, authn.ErrInvalid) {
		t.Errorf("EdDSA token from another issuer: err = %v", err)
	}

	cfg.JWKSURL = ""
	if c, err := tokenVerifier(cfg, quiet).Verify(context.Background(), hs); err != nil || c.Subject != "u1" {
		t.Errorf("HS256 without JWKS: %+v %v", c, err)
	}
}

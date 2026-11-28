package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/authn"
)

func TestRejectsHS256WhenJWKSConfigured(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	jwks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `{"keys":[{"kty":"OKP","crv":"Ed25519","kid":"k1","x":%q}]}`, base64.RawURLEncoding.EncodeToString(pub))
	}))
	defer jwks.Close()
	claims := jwt.MapClaims{"sub": "u1", "type": "access", "exp": time.Now().Add(time.Minute).Unix()}

	cfg := testConfig("")
	cfg.JWKSURL = jwks.URL
	v := tokenVerifier(cfg, quiet)

	hs, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(cfg.JWTSecret))
	if _, err := v.Verify(context.Background(), hs); !errors.Is(err, authn.ErrInvalid) {
		t.Errorf("HS256 token with JWKS configured: err = %v", err)
	}
	ed := jwt.NewWithClaims(jwt.SigningMethodEdDSA, claims)
	ed.Header["kid"] = "k1"
	raw, _ := ed.SignedString(priv)
	if c, err := v.Verify(context.Background(), raw); err != nil || c.Subject != "u1" {
		t.Errorf("EdDSA token: %+v %v", c, err)
	}

	cfg.JWKSURL = ""
	if c, err := tokenVerifier(cfg, quiet).Verify(context.Background(), hs); err != nil || c.Subject != "u1" {
		t.Errorf("HS256 without JWKS: %+v %v", c, err)
	}
}

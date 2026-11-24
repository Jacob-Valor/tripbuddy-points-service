package authn

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	// KeySetMinRefetch bounds refetches caused by unknown kids, so forged tokens cannot hammer the backend.
	KeySetMinRefetch = 60 * time.Second
	// KeySetMaxAge is how long fetched keys are trusted before the next Verify refreshes them;
	// a key the backend retires stops working within this time.
	KeySetMaxAge = 10 * time.Minute
	maxJWKSBody  = 64 << 10
	// fetchTimeout bounds one JWKS request.
	fetchTimeout = 5 * time.Second
)

// Claims are the parts of a verified access token this service uses.
type Claims struct {
	Subject     string
	Audience    []string
	Permissions []string // claim "bp": staff permissions such as bp.adjust
	ExpiresAt   time.Time
}

// Has reports whether the token grants permission p.
func (c Claims) Has(p string) bool { return slices.Contains(c.Permissions, p) }

// HasAudience reports whether the token was issued for aud.
func (c Claims) HasAudience(aud string) bool { return slices.Contains(c.Audience, aud) }

type tokenClaims struct {
	jwt.RegisteredClaims
	Type        string   `json:"type"`
	Permissions []string `json:"bp"`
}

func (t tokenClaims) toClaims() (Claims, error) {
	if t.Type != TypeAccess {
		return Claims{}, ErrWrongType
	}
	if t.Subject == "" || t.ExpiresAt == nil {
		return Claims{}, ErrInvalid
	}
	return Claims{Subject: t.Subject, Audience: t.Audience, Permissions: t.Permissions, ExpiresAt: t.ExpiresAt.UTC()}, nil
}

func parseErr(err error) error {
	if errors.Is(err, jwt.ErrTokenExpired) {
		return ErrExpired
	}
	return ErrInvalid
}

// HS256 verifies the backend's current shared-secret tokens; used while JWKS_URL is empty (T4 transition).
type HS256 string

func (secret HS256) Verify(_ context.Context, raw string) (Claims, error) {
	if secret == "" { // an empty HMAC key would accept anyone's forged token
		return Claims{}, ErrInvalid
	}
	var tc tokenClaims
	_, err := jwt.ParseWithClaims(raw, &tc, func(*jwt.Token) (any, error) { return []byte(secret), nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithExpirationRequired())
	if err != nil {
		return Claims{}, parseErr(err)
	}
	return tc.toClaims()
}

// KeySet verifies EdDSA tokens against the backend's JWKS (Ed25519 keys picked by kid).
type KeySet struct {
	// Now is the clock for key ages and token expiry; tests set it before the first Verify.
	Now func() time.Time

	url string
	log *slog.Logger

	mu          sync.Mutex
	keys        map[string]ed25519.PublicKey
	fetchedAt   time.Time
	attemptedAt time.Time
}

// NewKeySet returns a verifier for the JWKS at url. A failed fetch is logged to log and the keys
// already held are kept until KeySetMaxAge.
func NewKeySet(url string, log *slog.Logger) *KeySet {
	return &KeySet{Now: time.Now, url: url, log: log}
}

// Verify checks signature (EdDSA only), expiry and type=access, and returns the claims.
func (k *KeySet) Verify(ctx context.Context, raw string) (Claims, error) {
	var tc tokenClaims
	_, err := jwt.ParseWithClaims(raw, &tc, func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		return k.key(ctx, kid)
	}, jwt.WithValidMethods([]string{jwt.SigningMethodEdDSA.Alg()}), jwt.WithExpirationRequired(), jwt.WithTimeFunc(k.Now))
	if err != nil {
		return Claims{}, parseErr(err)
	}
	return tc.toClaims()
}

func (k *KeySet) key(ctx context.Context, kid string) (ed25519.PublicKey, error) {
	if kid == "" {
		return nil, ErrInvalid
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	now := k.Now()
	_, known := k.keys[kid]
	stale := now.Sub(k.fetchedAt) >= KeySetMaxAge
	if (stale || !known) && (k.attemptedAt.IsZero() || now.Sub(k.attemptedAt) >= KeySetMinRefetch) {
		k.attemptedAt = now
		keys, err := k.fetch(ctx)
		if err != nil {
			k.log.Error("jwks refresh failed", slog.String("url", k.url), slog.Any("error", err))
		} else {
			k.keys, k.fetchedAt = keys, now
		}
	}
	// Keys we could not refresh are not trusted past their age.
	if now.Sub(k.fetchedAt) >= KeySetMaxAge {
		return nil, ErrInvalid
	}
	if pub, ok := k.keys[kid]; ok {
		return pub, nil
	}
	return nil, ErrInvalid
}

func (k *KeySet) fetch(ctx context.Context) (map[string]ed25519.PublicKey, error) {
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, k.url, nil)
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("jwks fetch: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("jwks fetch: status %d", res.StatusCode)
	}
	var doc struct {
		Keys []struct {
			Kty, Crv, Kid, X string
		} `json:"keys"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, maxJWKSBody)).Decode(&doc); err != nil {
		return nil, fmt.Errorf("jwks decode: %w", err)
	}
	keys := map[string]ed25519.PublicKey{}
	for _, j := range doc.Keys {
		x, err := base64.RawURLEncoding.DecodeString(j.X)
		if j.Kty != "OKP" || j.Crv != "Ed25519" || j.Kid == "" || err != nil || len(x) != ed25519.PublicKeySize {
			continue // not a key we can use; other algorithms may share the set
		}
		keys[j.Kid] = ed25519.PublicKey(x)
	}
	return keys, nil
}

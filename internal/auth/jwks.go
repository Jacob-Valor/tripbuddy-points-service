package auth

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
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	// KeySetMinRefetch bounds refetches caused by unknown kids, so forged tokens cannot hammer the backend.
	KeySetMinRefetch = 60 * time.Second
	// KeySetMaxAge is how long fetched keys are used before the next Verify refreshes them; a key
	// identity retires stops working within this time, as long as the refresh succeeds.
	KeySetMaxAge = 10 * time.Minute
	// Leeway is the clock drift allowed on exp, nbf and iat between identity and this service (ID7).
	Leeway       = 30 * time.Second
	maxJWKSBody  = 64 << 10
	fetchTimeout = 5 * time.Second
)

// kidFormat is identity's key id, YYYY-MM-<n> (ID7, signing_keys CHECK).
var kidFormat = regexp.MustCompile(`^\d{4}-\d{2}-\d+$`)

// Claims are the parts of a verified access token this service uses.
type Claims struct {
	Subject     string
	Audience    []string
	Permissions []string // claim "bp": staff permissions such as bp.adjust
	ExpiresAt   time.Time
	SessionID   string    // claim "sid" (ID7); staff tokens must carry it
	AMR         []string  // claim "amr": how the person signed in (pwd, otp, totp; ID13)
	AuthTime    time.Time // claim "auth_time": when the person last proved who they are; zero when absent (ID13)
	AppUser     string    // claim "app_sub": the staff member's own app account (wallet user_id); empty when none
}

func (c Claims) Has(p string) bool { return slices.Contains(c.Permissions, p) }

func (c Claims) HasAudience(aud string) bool { return slices.Contains(c.Audience, aud) }

func (c Claims) HasAMR(method string) bool { return slices.Contains(c.AMR, method) }

// tokenClaims decodes only the claims above; any other claim is ignored (ID7).
type tokenClaims struct {
	jwt.RegisteredClaims
	Type        string           `json:"type"`
	Permissions []string         `json:"bp"`
	SessionID   string           `json:"sid"`
	AMR         []string         `json:"amr"`
	AuthTime    *jwt.NumericDate `json:"auth_time"`
	AppUser     string           `json:"app_sub"`
}

func (t tokenClaims) toClaims() (Claims, error) {
	if t.Type != TypeAccess {
		return Claims{}, ErrWrongType
	}
	if t.Subject == "" || t.ExpiresAt == nil {
		return Claims{}, ErrInvalid
	}
	c := Claims{Subject: t.Subject, Audience: t.Audience, Permissions: t.Permissions, ExpiresAt: t.ExpiresAt.UTC(),
		SessionID: t.SessionID, AMR: t.AMR, AppUser: t.AppUser}
	if t.AuthTime != nil {
		c.AuthTime = t.AuthTime.UTC()
	}
	return c, nil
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

// KeySet verifies EdDSA tokens from one issuer against its JWKS (Ed25519 keys picked by kid).
type KeySet struct {
	// Now is the clock for key ages and token expiry; tests set it before the first Verify.
	Now func() time.Time

	url, issuer  string
	staleIfError time.Duration
	log          *slog.Logger

	mu          sync.Mutex
	keys        map[string]ed25519.PublicKey
	fetchedAt   time.Time
	attemptedAt time.Time
	inflight    chan struct{} // closed when the running download ends; nil when none runs
}

// NewKeySet returns a verifier for tokens with iss = issuer, signed by a key in the JWKS at url.
// Keys are refreshed every KeySetMaxAge; while refreshes fail (logged to log) the last good keys
// stay trusted until staleIfError after they were fetched (ID6).
func NewKeySet(url, issuer string, staleIfError time.Duration, log *slog.Logger) *KeySet {
	return &KeySet{Now: time.Now, url: url, issuer: issuer, staleIfError: staleIfError, log: log}
}

// Verify checks signature (EdDSA only), issuer, exp / nbf / iat with Leeway, and type=access, and
// returns the claims.
func (k *KeySet) Verify(ctx context.Context, raw string) (Claims, error) {
	var tc tokenClaims
	_, err := jwt.ParseWithClaims(raw, &tc, func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		return k.key(ctx, kid)
	}, jwt.WithValidMethods([]string{jwt.SigningMethodEdDSA.Alg()}), jwt.WithExpirationRequired(),
		jwt.WithIssuer(k.issuer), jwt.WithIssuedAt(), jwt.WithLeeway(Leeway), jwt.WithTimeFunc(k.Now))
	if err != nil {
		return Claims{}, parseErr(err)
	}
	return tc.toClaims()
}

func (k *KeySet) key(ctx context.Context, kid string) (ed25519.PublicKey, error) {
	// A kid identity could not have issued is refused before the cache, so it never spends a refetch.
	if !kidFormat.MatchString(kid) {
		return nil, ErrInvalid
	}
	k.mu.Lock()
	now := k.Now()
	_, known := k.keys[kid]
	stale := now.Sub(k.fetchedAt) >= KeySetMaxAge
	switch {
	case (stale || !known) && (k.attemptedAt.IsZero() || now.Sub(k.attemptedAt) >= KeySetMinRefetch):
		// Download without the lock, so a slow identity does not stall tokens whose key is held.
		k.attemptedAt = now
		done := make(chan struct{})
		k.inflight = done
		k.mu.Unlock()
		// Waiters share this download, so it does not end with the caller who started it; fetch has
		// its own timeout.
		keys, err := k.fetch(context.WithoutCancel(ctx))
		k.mu.Lock()
		if err != nil {
			k.log.Error("jwks refresh failed", slog.String("url", k.url), slog.Any("error", err),
				slog.Duration("keys_age", now.Sub(k.fetchedAt)))
		} else {
			k.keys, k.fetchedAt = keys, now
		}
		k.inflight = nil
		close(done)
	case !known && k.inflight != nil:
		// The running download may bring this kid (cold start, rotation): wait for it, not refuse.
		done := k.inflight
		k.mu.Unlock()
		select {
		case <-done:
		case <-ctx.Done():
		}
		k.mu.Lock()
	}
	defer k.mu.Unlock()
	// Stale-if-error (ID6): a successful fetch replaces the whole set, so a removed key is dropped at
	// once; while fetches fail, the last good set is trusted up to staleIfError, then nothing is.
	if now.Sub(k.fetchedAt) >= k.staleIfError {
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
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, k.url, nil) //nolint:gosec // G704: k.url is JWKS_URL from config, never request data
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(req) //nolint:gosec // G704: same request, URL from config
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

// Package auth is the one place for token code: it verifies user JWTs (minted by tripbuddy-backend) and signed internal calls (HMAC
// with a single-use nonce).
package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// TypeAccess is the "type" claim tripbuddy-backend stamps on access tokens.
const TypeAccess = "access"

var (
	ErrExpired   = errors.New("token has expired")
	ErrInvalid   = errors.New("invalid token")
	ErrWrongType = errors.New("wrong token type")
)

// Signed internal calls (events and feed with EVENTS_SECRET, kill switches with ADMIN_SECRET), the
// same recipe as payments and identity so the backend has one signer: X-Signature = "sha256=" +
// hex(HMAC-SHA256(secret, METHOD \n PATH?QUERY \n X-Timestamp \n X-Nonce \n hex(SHA256(body)))).
// Method, target and a single-use nonce are signed, so a captured call cannot be replayed or
// redirected to another route.
const (
	SignaturePrefix = "sha256="
	// MaxClockSkew is how far X-Timestamp may be from now, either way.
	MaxClockSkew = 300 * time.Second
	// NonceTTL keeps a nonce past the clock window, so a replay is refused for as long as its
	// timestamp is valid.
	NonceTTL = 2 * MaxClockSkew
	// maxNonce is the longest X-Nonce accepted (request_nonces CHECK).
	maxNonce = 128
)

var (
	ErrBadSignature   = errors.New("bad request signature")
	ErrStaleTimestamp = errors.New("request timestamp outside the allowed window")
	ErrReplayed       = errors.New("request nonce already used")
)

// Nonces records used nonces per caller; pgnonces implements it on request_nonces (shared by every
// replica).
type Nonces interface {
	// Use records nonce for caller until expires and reports whether it was unused.
	Use(ctx context.Context, caller, nonce string, expires time.Time) (bool, error)
}

// Signed is one internal call as received. Path is the request target as sent (path and query).
type Signed struct {
	Method, Path, Timestamp, Nonce, Signature string
	Body                                      []byte
}

// Verifier checks calls signed with one caller's secret; its nonces are that caller's.
type Verifier struct {
	caller, secret string
	nonces         Nonces
	now            func() time.Time
}

func NewVerifier(caller, secret string, n Nonces, now func() time.Time) *Verifier {
	return &Verifier{caller: caller, secret: secret, nonces: n, now: now}
}

// Verify checks the signature and window first and records the nonce last, so an invalid request
// cannot burn a nonce. Any other error is the nonce store's.
func (v *Verifier) Verify(ctx context.Context, s Signed) error {
	if v.secret == "" || s.Nonce == "" || len(s.Nonce) > maxNonce {
		return ErrBadSignature
	}
	ts, err := strconv.ParseInt(s.Timestamp, 10, 64)
	if err != nil {
		return ErrStaleTimestamp
	}
	now := v.now()
	if d := now.Sub(time.Unix(ts, 0)); d > MaxClockSkew || d < -MaxClockSkew {
		return ErrStaleTimestamp
	}
	hexSig, ok := strings.CutPrefix(s.Signature, SignaturePrefix)
	if !ok {
		return ErrBadSignature
	}
	got, err := hex.DecodeString(hexSig)
	if err != nil || !hmac.Equal(got, requestMAC(v.secret, s)) {
		return ErrBadSignature
	}
	fresh, err := v.nonces.Use(ctx, v.caller, s.Nonce, now.Add(NonceTTL))
	if err != nil {
		return err
	}
	if !fresh {
		return ErrReplayed
	}
	return nil
}

func requestMAC(secret string, s Signed) []byte {
	sum := sha256.Sum256(s.Body)
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(strings.Join([]string{strings.ToUpper(s.Method), s.Path, s.Timestamp, s.Nonce, hex.EncodeToString(sum[:])}, "\n")))
	return m.Sum(nil)
}

// SignRequest signs an outgoing internal call with secret the way Verifier checks one: X-Timestamp
// (now), a fresh random X-Nonce and X-Signature over method, request target, timestamp, nonce and
// the hash of body (r's body).
func SignRequest(r *http.Request, secret string, now time.Time, body []byte) {
	s := Signed{Method: r.Method, Path: r.URL.RequestURI(), Timestamp: strconv.FormatInt(now.Unix(), 10), Nonce: rand.Text(), Body: body}
	r.Header.Set(HeaderTimestamp, s.Timestamp)
	r.Header.Set(HeaderNonce, s.Nonce)
	r.Header.Set(HeaderSignature, SignaturePrefix+hex.EncodeToString(requestMAC(secret, s)))
}

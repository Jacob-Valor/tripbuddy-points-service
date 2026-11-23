// Package authn verifies user JWTs (minted by tripbuddy-backend) and signatures on internal events.
package authn

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// TypeAccess is the "type" claim tripbuddy-backend stamps on access tokens.
const TypeAccess = "access"

var (
	ErrExpired   = errors.New("token has expired")
	ErrInvalid   = errors.New("invalid token")
	ErrWrongType = errors.New("wrong token type")
)

// VerifyAccess checks an HS256 access token and returns its user id (claim "sub").
func VerifyAccess(secret, raw string) (string, error) {
	if secret == "" { // an empty HMAC key would accept anyone's forged token
		return "", ErrInvalid
	}
	m := jwt.MapClaims{}
	_, err := jwt.ParseWithClaims(raw, m, func(*jwt.Token) (any, error) { return []byte(secret), nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithExpirationRequired())
	if errors.Is(err, jwt.ErrTokenExpired) {
		return "", ErrExpired
	}
	if err != nil {
		return "", ErrInvalid
	}
	if typ, _ := m["type"].(string); typ != TypeAccess {
		return "", ErrWrongType
	}
	sub, _ := m["sub"].(string)
	if sub == "" {
		return "", ErrInvalid
	}
	return sub, nil
}

// Signed internal calls (events with EVENTS_SECRET, admin calls with ADMIN_SECRET):
// X-Signature = "sha256=" + hex(HMAC-SHA256(secret, X-Timestamp + "." + raw body)).
const (
	SignaturePrefix = "sha256="
	// MaxClockSkew is how far X-Timestamp may be from now, either way.
	MaxClockSkew = 300 * time.Second
)

var (
	ErrBadSignature   = errors.New("bad request signature")
	ErrStaleTimestamp = errors.New("request timestamp outside the allowed window")
)

// SignRequest returns the X-Signature header value for body sent at unix second ts.
func SignRequest(secret string, ts int64, body []byte) string {
	return SignaturePrefix + hex.EncodeToString(requestMAC(secret, strconv.FormatInt(ts, 10), body))
}

// VerifyRequest checks the X-Timestamp and X-Signature headers of a signed internal call against body.
func VerifyRequest(secret, timestamp, signature string, body []byte, now time.Time) error {
	if secret == "" {
		return ErrBadSignature
	}
	ts, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return ErrStaleTimestamp
	}
	skew := now.Sub(time.Unix(ts, 0))
	if skew > MaxClockSkew || skew < -MaxClockSkew {
		return ErrStaleTimestamp
	}
	hexSig, ok := strings.CutPrefix(signature, SignaturePrefix)
	if !ok {
		return ErrBadSignature
	}
	got, err := hex.DecodeString(hexSig)
	if err != nil || !hmac.Equal(got, requestMAC(secret, timestamp, body)) {
		return ErrBadSignature
	}
	return nil
}

func requestMAC(secret, timestamp string, body []byte) []byte {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(timestamp))
	m.Write([]byte{'.'})
	m.Write(body)
	return m.Sum(nil)
}

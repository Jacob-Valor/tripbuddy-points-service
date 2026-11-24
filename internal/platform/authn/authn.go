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
)

// TypeAccess is the "type" claim tripbuddy-backend stamps on access tokens.
const TypeAccess = "access"

var (
	ErrExpired   = errors.New("token has expired")
	ErrInvalid   = errors.New("invalid token")
	ErrWrongType = errors.New("wrong token type")
)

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

// Package authntest signs internal requests the way the Python relay and the ops scripts do, for
// tests of the signed endpoints. It re-implements the protocol on purpose: tests must not share the
// verifier's code.
package authntest

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strconv"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/authn"
)

// Sign returns the X-Signature header value for body sent at unix second ts.
func Sign(secret string, ts int64, body []byte) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(strconv.FormatInt(ts, 10) + "."))
	m.Write(body)
	return authn.SignaturePrefix + hex.EncodeToString(m.Sum(nil))
}

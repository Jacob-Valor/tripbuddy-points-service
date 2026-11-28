// Package authntest signs internal requests the way the backend signer (relay, admin, feed reader)
// and the ops scripts do, for tests of the signed endpoints. It re-implements the protocol on
// purpose: tests must not share the verifier's code.
package authntest

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
)

// Sign is the X-Signature value: "sha256=" + hex(HMAC-SHA256(secret,
// METHOD \n PATH?QUERY \n TIMESTAMP \n NONCE \n hex(SHA256(body)))).
func Sign(secret, method, target string, ts int64, nonce string, body []byte) string {
	sum := sha256.Sum256(body)
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(strings.Join([]string{strings.ToUpper(method), target, strconv.FormatInt(ts, 10), nonce, hex.EncodeToString(sum[:])}, "\n")))
	return "sha256=" + hex.EncodeToString(m.Sum(nil))
}

// SignRequest sets X-Timestamp, a fresh random X-Nonce and X-Signature on r, whose body is body.
func SignRequest(r *http.Request, secret string, ts int64, body []byte) {
	nonce := rand.Text()
	r.Header.Set("X-Timestamp", strconv.FormatInt(ts, 10))
	r.Header.Set("X-Nonce", nonce)
	r.Header.Set("X-Signature", Sign(secret, r.Method, r.URL.RequestURI(), ts, nonce, body))
}

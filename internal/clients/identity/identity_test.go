package identity_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/paperplanehq/tripbuddy-points-service/internal/clients/identity"
)

// Only a 404 means "no verified account"; every other failure is an error, so an identity outage
// never reads as creators without a bank account.
func TestPayoutAccountAnswers(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		body   string
		ok     bool
		err    bool
	}{
		"verified":                  {http.StatusOK, `{"data":{"bank":"BCEL","account_name":"Noy","account_number":"0100","verified_at":"2026-12-01T00:00:00Z"}}`, true, false},
		"no verified account":       {http.StatusNotFound, ``, false, false},
		"identity down":             {http.StatusServiceUnavailable, ``, false, true},
		"signature refused":         {http.StatusUnauthorized, ``, false, true},
		"account number missing":    {http.StatusOK, `{"data":{"bank":"BCEL"}}`, false, true},
		"not the expected envelope": {http.StatusOK, `[]`, false, true},
	} {
		t.Run(name, func(t *testing.T) {
			var signed bool
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.EscapedPath() != "/internal/v1/creators/u%201/payout-account" {
					t.Errorf("path = %q", r.URL.EscapedPath())
				}
				signed = r.Header.Get("X-Signature") == "signed"
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			c := identity.New(srv.URL+"/", func(r *http.Request, _ []byte) { r.Header.Set("X-Signature", "signed") }, nil)
			a, ok, err := c.PayoutAccount(context.Background(), "u 1")
			if ok != tc.ok || (err != nil) != tc.err || !signed {
				t.Fatalf("ok = %v, err = %v, signed = %v", ok, err, signed)
			}
			var se *identity.StatusError
			if tc.status >= 500 && !errors.As(err, &se) {
				t.Errorf("err = %v, want a StatusError", err)
			}
			if ok && (a.Bank != "BCEL" || a.AccountNumber != "0100") {
				t.Errorf("account = %+v", a)
			}
		})
	}
}

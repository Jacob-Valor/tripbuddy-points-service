// Package identity calls identity's signed payout-account lookup (intent 0043 spec req. 16):
// GET /internal/v1/creators/{user_id}/payout-account. The answer holds a bank account number; it
// never appears in errors or logs.
package identity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Sign signs the outgoing request (auth.SignRequest with IDENTITY_SECRET, wired in cmd/admin).
type Sign func(r *http.Request, body []byte)

type Client struct {
	baseURL string
	sign    Sign
	hc      *http.Client
}

// New returns a client for baseURL (IDENTITY_URL). hc nil uses a client with a 10 s timeout.
func New(baseURL string, sign Sign, hc *http.Client) *Client {
	if hc == nil {
		hc = &http.Client{Timeout: 10 * time.Second}
	}
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), sign: sign, hc: hc}
}

// Account is a creator's verified payout account.
type Account struct {
	Bank          string    `json:"bank"`
	AccountName   string    `json:"account_name"`
	AccountNumber string    `json:"account_number"`
	VerifiedAt    time.Time `json:"verified_at"`
}

// StatusError is an answer other than 200 or 404.
type StatusError struct{ Status int }

func (e *StatusError) Error() string {
	return fmt.Sprintf("identity payout account: HTTP %d", e.Status)
}

// PayoutAccount is userID's verified payout account, the data of the shared JSON envelope; ok is
// false on 404 (none verified).
func (c *Client) PayoutAccount(ctx context.Context, userID string) (Account, bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		c.baseURL+"/internal/v1/creators/"+url.PathEscape(userID)+"/payout-account", http.NoBody)
	if err != nil {
		return Account{}, false, errors.New("identity payout account: bad base URL")
	}
	req.Header.Set("Accept", "application/json")
	c.sign(req, nil)
	resp, err := c.hc.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return Account{}, false, fmt.Errorf("identity payout account: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return Account{}, false, nil
	default:
		return Account{}, false, &StatusError{Status: resp.StatusCode}
	}
	var env struct {
		Data Account `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&env); err != nil {
		return Account{}, false, errors.New("identity payout account: the answer is not a payout account")
	}
	a := env.Data
	if a.Bank == "" || a.AccountNumber == "" {
		return Account{}, false, errors.New("identity payout account: bank or account number missing")
	}
	return a, true, nil
}

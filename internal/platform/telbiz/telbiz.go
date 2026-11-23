// Package telbiz sends SMS through Telbiz (Laos): OAuth client-credentials token, then
// smsservice/newtransaction. Port of tripbuddy-backend's telbiz_client.py, except that TLS is
// verified. Errors and logs never carry the secret, the token or the phone number.
package telbiz

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// DefaultURL is the Telbiz API.
const DefaultURL = "https://api.telbiz.la"

const (
	tokenPath = "/api/v1/connect/token" //nolint:gosec // G101: URL path, not a credential
	smsPath   = "/api/v1/smsservice/newtransaction"
	grantType = "client_credentials"
	scope     = "Telbiz_API_SCOPE profile openid"
	// Title is the SMS header; Telbiz accepts Default, News, Promotion, OTP, Info, Unknown.
	Title = "Info"
)

type Client struct {
	baseURL  string
	clientID string
	secret   string
	hc       *http.Client

	mu    sync.Mutex
	token string
}

// New returns a client for baseURL (DefaultURL in production). hc nil uses a client with a 15 s
// timeout; TLS is verified either way.
func New(baseURL, clientID, secret string, hc *http.Client) *Client {
	if hc == nil {
		hc = &http.Client{Timeout: 15 * time.Second}
	}
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), clientID: clientID, secret: secret, hc: hc}
}

// ErrPhone is a number that is not a Lao mobile number.
var ErrPhone = errors.New("telbiz: not a Lao mobile number (20/30 + up to 8 digits)")

// NormalisePhone turns +856 20 xxxx xxxx, 856…, 020… or 20… into the 20xxxxxxxx / 30xxxxxxxx form
// Telbiz expects.
func NormalisePhone(phone string) (string, error) {
	var b strings.Builder
	for _, r := range phone {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	digits := b.String()
	if strings.HasPrefix(digits, "856") && len(digits) > 10 {
		digits = digits[3:]
	}
	if strings.HasPrefix(digits, "0") && len(digits) == 11 {
		digits = digits[1:]
	}
	if len(digits) < 3 || len(digits) > 10 || (!strings.HasPrefix(digits, "20") && !strings.HasPrefix(digits, "30")) {
		return "", ErrPhone
	}
	return digits, nil
}

// StatusError is a non-2xx answer.
type StatusError struct {
	Op     string
	Status int
}

func (e *StatusError) Error() string { return fmt.Sprintf("telbiz %s: HTTP %d", e.Op, e.Status) }

// SendSMS sends message to phone with the Info header. A 401/419 (expired token) gets one retry
// with a fresh token.
func (c *Client) SendSMS(ctx context.Context, phone, message string) error {
	phone, err := NormalisePhone(phone)
	if err != nil {
		return err
	}
	body := map[string]string{"Title": Title, "Message": message, "Phone": phone}
	for attempt := 0; ; attempt++ {
		token, err := c.accessToken(ctx, attempt > 0)
		if err != nil {
			return err
		}
		status, err := c.post(ctx, "sms", smsPath, body, "bearer "+token, nil)
		if err != nil {
			return err
		}
		if (status == http.StatusUnauthorized || status == 419) && attempt == 0 {
			continue
		}
		if status < 200 || status > 299 {
			return &StatusError{Op: "sms", Status: status}
		}
		return nil
	}
}

func (c *Client) accessToken(ctx context.Context, refresh bool) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" && !refresh {
		return c.token, nil
	}
	c.token = ""
	req := map[string]string{"ClientID": c.clientID, "GrantType": grantType, "Scope": scope, "Secret": c.secret}
	var resp struct {
		AccessToken  string `json:"accessToken"`
		AccessToken2 string `json:"access_token"`
	}
	status, err := c.post(ctx, "token", tokenPath, req, "", &resp)
	if err != nil {
		return "", err
	}
	if status < 200 || status > 299 {
		return "", &StatusError{Op: "token", Status: status}
	}
	token := resp.AccessToken
	if token == "" {
		token = resp.AccessToken2
	}
	if token == "" {
		return "", errors.New("telbiz token: no access token in response")
	}
	c.token = token
	return token, nil
}

// post sends JSON and decodes a 2xx JSON body into out (when non-nil); it returns the status.
func (c *Client) post(ctx context.Context, op, path string, body any, auth string, out any) (int, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return 0, fmt.Errorf("telbiz %s: %w", op, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(b))
	if err != nil {
		return 0, fmt.Errorf("telbiz %s: bad base URL", op)
	}
	req.Header.Set("Content-Type", "application/json")
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return 0, fmt.Errorf("telbiz %s: %w", op, err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return 0, fmt.Errorf("telbiz %s: read body: %w", op, err)
	}
	if out != nil && resp.StatusCode >= 200 && resp.StatusCode <= 299 {
		if err := json.Unmarshal(data, out); err != nil {
			return 0, fmt.Errorf("telbiz %s: decode body: %w", op, err)
		}
	}
	return resp.StatusCode, nil
}

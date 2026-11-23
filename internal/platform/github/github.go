// Package github sends repository_dispatch events (POST /repos/{owner}/{repo}/dispatches). The
// token is sent only in the Authorization header and never appears in errors.
package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// DefaultURL is the public GitHub REST API.
const DefaultURL = "https://api.github.com"

// repoPattern is owner/name as GitHub allows them.
var repoPattern = regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`)

// ValidRepository reports whether repo looks like owner/name.
func ValidRepository(repo string) bool { return repoPattern.MatchString(repo) }

type Client struct {
	baseURL string
	token   string
	hc      *http.Client
}

// New returns a client for baseURL (DefaultURL in production). hc nil uses a client with a 10 s
// timeout; TLS is verified either way.
func New(baseURL, token string, hc *http.Client) *Client {
	if hc == nil {
		hc = &http.Client{Timeout: 10 * time.Second}
	}
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), token: token, hc: hc}
}

// StatusError is a non-204 answer; Message is GitHub's error message, if any.
type StatusError struct {
	Status  int
	Message string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("github dispatch: HTTP %d %s", e.Status, e.Message)
}

// Dispatch sends a repository_dispatch event of eventType with clientPayload to repo (owner/name).
func (c *Client) Dispatch(ctx context.Context, repo, eventType string, clientPayload any) error {
	if !ValidRepository(repo) {
		return errors.New("github dispatch: repository must be owner/name")
	}
	body, err := json.Marshal(map[string]any{"event_type": eventType, "client_payload": clientPayload})
	if err != nil {
		return fmt.Errorf("github dispatch: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/repos/"+repo+"/dispatches", bytes.NewReader(body))
	if err != nil {
		return errors.New("github dispatch: bad base URL")
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	resp, err := c.hc.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("github dispatch: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNoContent {
		return nil
	}
	var e struct {
		Message string `json:"message"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&e)
	return &StatusError{Status: resp.StatusCode, Message: e.Message}
}

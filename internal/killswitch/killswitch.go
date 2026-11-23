// Package killswitch owns the kill switches (intent 0002, spec req. 1-4): keys, validation, and
// the list/set service behind the admin API. A key with no row is on. Pure: storage goes through
// Repo (internal/killswitch/pgrepo). The ledger reads switches through its own narrow port.
package killswitch

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// Keys read by the earn path today.
const (
	EarnRulePost       = "earn.rule.post"
	EarnCategoryCreate = "earn.category.create"
)

// MinReason is the shortest reason accepted for a change (spec req. 3).
const MinReason = 5

// key mirrors the kill_switches.key CHECK in migration 00004.
var key = regexp.MustCompile(`^(earn\.rule\.[a-z][a-z0-9_]{0,63}|earn\.category\.(daily|create|visit|play)|redeem\.all|redeem\.vendor\.[A-Za-z0-9_-]{1,64}|payout\.all|game\.wheel|game\.sponsor\.[A-Za-z0-9_-]{1,64})$`)

// ValidKey reports whether k is a kill switch key (spec req. 1).
func ValidKey(k string) bool { return key.MatchString(k) }

// Switch is one switch row.
type Switch struct {
	Key       string    `json:"key"`
	Off       bool      `json:"off"`
	Reason    string    `json:"reason"`
	ChangedBy string    `json:"changed_by"`
	ChangedAt time.Time `json:"changed_at"`
}

// Change is an admin's request to turn a switch on or off.
type Change struct {
	Key     string
	Off     bool
	Reason  string
	ActorID string
}

// Error is a rejected change with a stable code; the HTTP layer answers it with 422.
type Error struct {
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

func invalid(msg string) error { return &Error{Code: "VALIDATION_ERROR", Message: msg} }

// ErrBusy means the database gave up waiting; nothing was written and the caller may retry.
var ErrBusy = errors.New("kill switches busy")

// Repo is the storage port; internal/killswitch/pgrepo implements it.
type Repo interface {
	List(ctx context.Context) ([]Switch, error)
	// Off returns which of keys are switched off.
	Off(ctx context.Context, keys []string) ([]string, error)
	// Save upserts the switch and appends its append-only audit row in one transaction.
	Save(ctx context.Context, s Switch) (Switch, error)
}

type Service struct {
	repo Repo
	now  func() time.Time
}

func NewService(repo Repo, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{repo: repo, now: now}
}

// List returns every switch that has been set, by key.
func (s *Service) List(ctx context.Context) ([]Switch, error) {
	out, err := s.repo.List(ctx)
	if out == nil {
		out = []Switch{}
	}
	return out, err
}

// Set validates and records one change.
func (s *Service) Set(ctx context.Context, c Change) (Switch, error) {
	if !ValidKey(c.Key) {
		return Switch{}, invalid("unknown kill switch key")
	}
	reason := strings.TrimSpace(c.Reason)
	if utf8.RuneCountInString(reason) < MinReason {
		return Switch{}, invalid("reason must be at least 5 characters")
	}
	actor := strings.TrimSpace(c.ActorID)
	if actor == "" {
		return Switch{}, invalid("actor_id is required")
	}
	return s.repo.Save(ctx, Switch{Key: c.Key, Off: c.Off, Reason: reason, ChangedBy: actor, ChangedAt: s.now().UTC().Truncate(time.Microsecond)})
}

// Off returns which of keys are switched off; it satisfies ledger.Switches.
func (s *Service) Off(ctx context.Context, keys ...string) ([]string, error) {
	return s.repo.Off(ctx, keys)
}

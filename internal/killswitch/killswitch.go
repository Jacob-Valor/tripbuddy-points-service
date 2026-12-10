// Package killswitch owns the kill switches (intent 0002, spec req. 1-4): keys, validation, and
// the list/set service behind the admin API. A key with no row is on. Pure: storage goes through
// Repo (internal/killswitch/pgrepo), which is also what the ledger reads switches from (its own
// narrow port).
package killswitch

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/audit"
	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// KeyPattern is the grammar of a key, as the kill_switches.key CHECK says it (db vocabulary test).
// The earn keys come from earn, which owns its rule and category names; ledger.funder_shadow is the
// ledger's (intent 0028), and so are the redeem keys (voucher scans, and redeem.issue for voucher
// issue, intent 0034); creator.earn and creator.guarantee are creator cash's (intents 0042, 0044);
// the rest are stored for the features that will read them.
var KeyPattern = `^(` + regexp.QuoteMeta(earn.RuleSwitchPrefix) + `[a-z][a-z0-9_]{0,63}` +
	`|` + regexp.QuoteMeta(earn.CategorySwitchPrefix) + `(` + strings.Join(earn.Categories, "|") + `)` +
	`|redeem\.all|redeem\.issue|redeem\.vendor\.[A-Za-z0-9_-]{1,64}|payout\.all|game\.wheel|game\.sponsor\.[A-Za-z0-9_-]{1,64}|ledger\.funder_shadow|creator\.earn|creator\.guarantee)$`

var key = regexp.MustCompile(KeyPattern)

type Switch struct {
	Key       string    `json:"key"`
	Off       bool      `json:"off"`
	Reason    string    `json:"reason"`
	ChangedBy string    `json:"changed_by"`
	ChangedAt time.Time `json:"changed_at"`
}

type Change struct {
	Key     string
	Off     bool
	Reason  string
	ActorID string
}

// Repo is the storage port; internal/killswitch/pgrepo implements it.
type Repo interface {
	List(ctx context.Context) ([]Switch, error)
	// Off returns which of keys are switched off.
	Off(ctx context.Context, keys ...string) ([]string, error)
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

func (s *Service) List(ctx context.Context) ([]Switch, error) {
	out, err := s.repo.List(ctx)
	if out == nil {
		out = []Switch{}
	}
	return out, err
}

// Set validates and records one change. A bad reason is audit's REASON_REQUIRED (the staff API's
// answer); the signed internal route has always answered VALIDATION_ERROR and maps it itself.
func (s *Service) Set(ctx context.Context, c Change) (Switch, error) {
	if e := audit.ValidReason(c.Reason); e != nil {
		return Switch{}, e
	}
	if !key.MatchString(c.Key) {
		return Switch{}, apperr.Validation("unknown kill switch key")
	}
	actor := strings.TrimSpace(c.ActorID)
	if actor == "" {
		return Switch{}, apperr.Validation("actor_id is required")
	}
	return s.repo.Save(ctx, Switch{Key: c.Key, Off: c.Off, Reason: strings.TrimSpace(c.Reason), ChangedBy: actor, ChangedAt: s.now().UTC()})
}

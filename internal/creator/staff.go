package creator

import (
	"context"
	"slices"
	"time"
)

const (
	// DefaultListLimit and MaxListLimit are the staff adjustments list's rule (adjust): absent or
	// <= 0 is the default, above the maximum is clamped. The contract's limit says the same.
	DefaultListLimit = 50
	MaxListLimit     = 200
)

// Creator is one creators row (version >= 1) with the snapshots the staff view shows.
type Creator struct {
	UserID             string
	Version            int64
	PayoutReady        bool
	PayoutReadyFirstAt *time.Time
	UpdatedAt          time.Time
	// Latest is the highest stored version: founding window and target come from it.
	Latest Snapshot
	// InForce is the snapshot in force on the day asked for; nil when none is.
	InForce *Snapshot
}

// Filter is the staff list's query (req. 11); empty Basis and nil PayoutReady match every creator.
type Filter struct {
	Basis       string
	PayoutReady *bool
	Limit       int
}

// Repo is the staff read port; internal/creator/pgrepo implements it.
type Repo interface {
	// List returns creators matching f (Basis is today's basis on day), newest updated_at first.
	List(ctx context.Context, f Filter, day time.Time) ([]Creator, error)
	// Get returns one creator with InForce for day; ok is false when there is no row of version >= 1.
	Get(ctx context.Context, userID string, day time.Time) (c Creator, ok bool, err error)
	// History is every stored snapshot of the user, highest version first.
	History(ctx context.Context, userID string) ([]Snapshot, error)
}

// Staff answers the staff creators routes (req. 11-12); "today" is the Lao date of now in loc.
type Staff struct {
	repo Repo
	loc  *time.Location
	now  func() time.Time
}

func NewStaff(repo Repo, loc *time.Location, now func() time.Time) *Staff {
	if now == nil {
		now = time.Now
	}
	return &Staff{repo: repo, loc: loc, now: now}
}

// Today is the Lao date the staff view judges eligibility on. A request reads it once and passes
// it to List or Get and to its view, so a request across Lao midnight filters and shows one day.
func (s *Staff) Today() time.Time { return dateOf(s.now().In(s.loc)) }

// List validates f (an unknown basis is *Invalid) and lists creators as of day (Today).
func (s *Staff) List(ctx context.Context, f Filter, day time.Time) ([]Creator, error) {
	if f.Basis != "" && !slices.Contains(Bases, f.Basis) {
		return nil, invalid("basis must be one of %v", Bases)
	}
	switch {
	case f.Limit <= 0:
		f.Limit = DefaultListLimit
	case f.Limit > MaxListLimit:
		f.Limit = MaxListLimit
	}
	return s.repo.List(ctx, f, day)
}

// Get returns one creator as of day (Today) and its history; ok is false when the user was never
// a creator.
func (s *Staff) Get(ctx context.Context, userID string, day time.Time) (Creator, []Snapshot, bool, error) {
	c, ok, err := s.repo.Get(ctx, userID, day)
	if err != nil || !ok {
		return Creator{}, nil, false, err
	}
	h, err := s.repo.History(ctx, userID)
	if err != nil {
		return Creator{}, nil, false, err
	}
	return c, h, true, nil
}

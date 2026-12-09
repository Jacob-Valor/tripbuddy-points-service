package report

import (
	"context"
	"fmt"
	"regexp"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// SponsorIDPattern is a sponsor id: the sid of funder sponsor:{sid} (entry_moves.funder CHECK,
// migration 00023; db/vocabulary_test.go ties the two).
const SponsorIDPattern = `^[A-Za-z0-9_-]{1,64}$`

var sponsorID = regexp.MustCompile(SponsorIDPattern)

// StatementMoves is what one sponsor's points did, read from entry_moves (intent 0033): Held* is
// moves into the users' sponsor accounts minus moves out, before each instant; the rest are moves
// of [start, end).
type StatementMoves struct {
	HeldAtStart, HeldAtEnd       int64
	Given, Returned              int64 // into users: from the sponsor's account; from an end account
	Redeemed, Expired, TakenBack int64 // out of users, by end account
	Others                       int64 // points moved in or out with any other account (none today)
}

// Statement is a sponsor statement for one Lao month (intent 0033): integers, adding up
// (ClosingHeld = OpeningHeld + Given + Returned - Redeemed - Expired - TakenBack).
type Statement struct {
	SponsorID   string
	Month       time.Time // first day of the Lao month, as a UTC date
	From, To    time.Time // the Lao month as UTC instants, [From, To)
	OpeningHeld int64
	Given       int64
	Returned    int64
	Redeemed    int64
	Expired     int64
	TakenBack   int64
	ClosingHeld int64
}

// StatementStore reads entry_moves; report/pgrepo implements it.
type StatementStore interface {
	SponsorMoves(ctx context.Context, funder string, start, end time.Time) (StatementMoves, error)
}

// Statements builds sponsor statements from the funder-account moves.
type Statements struct {
	store StatementStore
	now   func() time.Time
}

func NewStatements(st StatementStore, now func() time.Time) *Statements {
	if now == nil {
		now = time.Now
	}
	return &Statements{store: st, now: now}
}

// StatementGrace is how long after the Lao month end a statement waits: a move carries its entry's
// created_at, taken before the commit, so a write can still land inside a month just after it ended.
// Same grace as the month close (ledger.CloseGrace).
const StatementGrace = 15 * time.Minute

// Sponsor is sid's statement for month (any day of it). A month is refused until StatementGrace
// after it ended in Lao time, like cmd/report: a statement Finance bills from must not change after
// it is read.
func (s *Statements) Sponsor(ctx context.Context, sid string, month time.Time) (Statement, error) {
	if !sponsorID.MatchString(sid) {
		return Statement{}, apperr.Validation("sponsor id must be 1-64 of A-Z, a-z, 0-9, _ and -")
	}
	month = time.Date(month.Year(), month.Month(), 1, 0, 0, 0, 0, time.UTC)
	start, end := earn.LaoMonthBounds(month)
	if s.now().Before(end.Add(StatementGrace)) {
		return Statement{}, apperr.New(apperr.Invalid, "MONTH_NOT_FINISHED", "The month has not ended in Lao time (plus a 15 minute grace)")
	}
	m, err := s.store.SponsorMoves(ctx, "sponsor:"+sid, start, end)
	if err != nil {
		return Statement{}, err
	}
	st := Statement{
		SponsorID: sid, Month: month, From: start, To: end,
		OpeningHeld: m.HeldAtStart, Given: m.Given, Returned: m.Returned,
		Redeemed: m.Redeemed, Expired: m.Expired, TakenBack: m.TakenBack, ClosingHeld: m.HeldAtEnd,
	}
	// A move to or from an account with no statement line (today none can be written) would break
	// the sum: refuse rather than show a statement that does not add up.
	if m.Others != 0 {
		return Statement{}, fmt.Errorf("report: sponsor %s moved %d points with accounts a statement has no line for", sid, m.Others)
	}
	return st, nil
}

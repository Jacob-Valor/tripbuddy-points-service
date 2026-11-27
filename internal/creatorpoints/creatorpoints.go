// Package creatorpoints owns Creator Points (intent 0016, decision C1): the points a creator earns
// from counted views and clicks, the balance rules (available, pending, activity) and cash-out
// requests. Its tables are separate from the Buddy Point ledger on purpose: these points can become
// cash, Buddy Points cannot. Pure: storage goes through Repo (internal/creatorpoints/pgrepo).
package creatorpoints

import (
	"context"
	"strconv"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// SwitchPayout is the kill switch (db/migrations/00004) that pauses cash-outs.
const SwitchPayout = "payout.all"

// Settings are the server-owned rates and limits the app only echoes (contract: "the app never
// hard-codes 10 LAK, 5,000 or the CPM / CPC rates"). The values come from config.
type Settings struct {
	LAKPerPoint       int64
	MinCashOutPoints  int64
	PayoutDaysMin     int
	PayoutDaysMax     int
	ViewPointsPer1000 int64 // points paid per 1,000 counted views (reported, not recomputed)
	ClickPoints       int64 // points paid per counted click (reported, not recomputed)
	MinWatchSeconds   int   // shortest watch that counts as a view
}

var (
	errPaused = apperr.New(apperr.Unavailable, "CASH_OUT_PAUSED", "Cash-outs are paused; try again later")

	errNoAccount = apperr.New(apperr.Invalid, "NO_PAYOUT_ACCOUNT", "Add a verified payout account to cash out")
)

func errBelowMinimum(min int64) *apperr.Error {
	return apperr.New(apperr.Invalid, "BELOW_MINIMUM", "The minimum cash-out is "+strconv.FormatInt(min, 10)+" points")
}

func errInsufficient() *apperr.Error {
	return apperr.New(apperr.Invalid, "INSUFFICIENT_POINTS", "Not enough available points")
}

// Switches reports which kill switches are off (killswitch/pgrepo implements it).
type Switches interface {
	Off(ctx context.Context, keys ...string) ([]string, error)
}

// Balance is what the creator can and cannot spend. Available never includes pending or activity.
type Balance struct {
	Available int64
	Pending   int64
	Activity  int64
}

// Totals are the views and clicks earned in a window (activity is never part of it).
type Totals struct {
	ViewPoints, ViewCount, ClickPoints, ClickCount int64
}

// Earned is the points paid in the window.
func (t Totals) Earned() int64 { return t.ViewPoints + t.ClickPoints }

// DayTotal is one source's earnings on one UTC day (YYYY-MM-DD).
type DayTotal struct {
	Day, Source   string
	Points, Count int64
}

type PostTotal struct {
	PostID                string
	Views, Clicks, Points int64
}

// PostDetail is one post, all time. PostedAt is the post.created decision, else its first entry.
type PostDetail struct {
	Totals
	Pending  int64
	PostedAt time.Time
}

type Account struct {
	ID          string `json:"id"`
	BankName    string `json:"bankName"`
	AccountName string `json:"accountName"`
	Last4       string `json:"last4"`
}

// CashOut is the contract's CashOutRequest.
type CashOut struct {
	ID              string    `json:"id"`
	Points          int64     `json:"points"`
	LAK             int64     `json:"lak"`
	Account         Account   `json:"account"`
	Status          string    `json:"status"`
	RequestedAt     time.Time `json:"requestedAt"`
	CheckWithinDays int       `json:"checkWithinDays"`
	RemainingPoints int64     `json:"remainingPoints"`
}

// NewCashOut is a request that passed every check and is ready to store with its debit entry.
type NewCashOut struct {
	CashOut
	UserID         string
	IdempotencyKey string
}

// Store is the read and write surface of one creator's data; in Repo.Locked it runs in one
// transaction. Missing rows are (nil, nil) for lookups and apperr.NotFound for a requested id.
type Store interface {
	Balance(ctx context.Context, userID string, now time.Time) (Balance, error)
	Earned(ctx context.Context, userID string, from, to time.Time) (Totals, error)
	// EarnedByDay lists views and clicks per UTC day; postID "" means every post.
	EarnedByDay(ctx context.Context, userID, postID string, from, to time.Time) ([]DayTotal, error)
	Posts(ctx context.Context, userID string, from, to time.Time, sort string, limit int) (items []PostTotal, total int, err error)
	Post(ctx context.Context, userID, postID string, now time.Time) (*PostDetail, error)
	// Account is the creator's verified payout account, or nil.
	Account(ctx context.Context, userID string) (*Account, error)
	CashOuts(ctx context.Context, userID string) ([]CashOut, error)
	CashOut(ctx context.Context, userID, id string) (*CashOut, error)
	CashOutByKey(ctx context.Context, userID, key string) (*CashOut, error)
	// InsertCashOut writes the debit entry and the request together.
	InsertCashOut(ctx context.Context, c NewCashOut) error
}

// Repo is the storage port; internal/creatorpoints/pgrepo implements it.
type Repo interface {
	Store
	// Locked runs fn in one transaction holding the creator's balance lock, so concurrent
	// cash-outs of one creator run one after another and cannot overspend.
	Locked(ctx context.Context, userID string, fn func(Store) error) error
}

type Service struct {
	repo Repo
	sw   Switches
	set  Settings
	now  func() time.Time
	id   func() string
}

func NewService(repo Repo, sw Switches, set Settings, now func() time.Time, newID func() string) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{repo: repo, sw: sw, set: set, now: now, id: newID}
}

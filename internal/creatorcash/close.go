package creatorcash

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
)

// Line is one creator's close (req. 14-16), whole LAK: Full A, Capped K = min(A, cap), Cut P after
// the budget factor, Held H over the budget, Final F = P − H, and Estimate, the sum of the post_day
// rows of the month. MonthClose = F − Estimate is the month_close row.
type Line struct {
	UserID   string
	Full     int64
	Capped   int64
	Cut      int64
	Held     int64
	Final    int64
	Estimate int64
	// EntryID is the stored month_close row (read side only).
	EntryID int64
}

// MonthClose is the month_close row's signed amount: the creator's rows of the month then add up
// to exactly F.
func (l Line) MonthClose() int64 { return l.Final - l.Estimate }

// OverCap is the part of A over the cap: not owed, not held, never paid.
func (l Line) OverCap() int64 { return l.Full - l.Capped }

// Run is the month's run row (creator_month_closes).
type Run struct {
	Month                              time.Time
	Budget, Cap                        int64
	Reel, ReelFloor, Photo, PhotoFloor Rate
	FloorNum, FloorDen                 int64
	FactorNum, FactorDen               int64
	Full, Capped, Cut, Held, Final     int64
	StartedAt, FinishedAt              time.Time
}

// Creator is what the close reads per creator: the full amount of each counted day (the highest
// revision's quantity at the day's stored rate) and the post_day estimate.
type Creator struct {
	UserID   string
	Days     []DayCount
	Estimate int64
}

// DayCount is one counted day of the month.
type DayCount struct {
	Quantity int64
	Rate     Rate
}

// Compute is the close math (req. 14-15), exact integers, each step rounded down to whole LAK:
// cap first, then the budget factor max(floor ratio, B ÷ E) when E > B, then a hold in proportion
// to P when the floor kept the sum of P above B. creators keep their order.
func Compute(creators []Creator, budget int64, r Rates) (Run, []Line) {
	run := Run{Budget: budget, Cap: r.Cap, Reel: r.Reel, ReelFloor: r.ReelFloor, Photo: r.Photo, PhotoFloor: r.PhotoFloor, FactorNum: 1, FactorDen: 1}
	run.FloorNum, run.FloorDen = r.FloorRatio()
	lines := make([]Line, len(creators))
	for i, c := range creators {
		l := Line{UserID: c.UserID, Estimate: c.Estimate}
		for _, d := range c.Days {
			l.Full += Amount(d.Quantity, d.Rate)
		}
		l.Capped = min(l.Full, r.Cap)
		lines[i] = l
		run.Full += l.Full
		run.Capped += l.Capped
	}
	if run.Capped > budget {
		// factor = max(floor ratio, B/E): compare floorNum × E with B × floorDen.
		if mulCmp(run.FloorNum, run.Capped, budget, run.FloorDen) > 0 {
			run.FactorNum, run.FactorDen = run.FloorNum, run.FloorDen
		} else {
			run.FactorNum, run.FactorDen = reduce(budget, run.Capped)
		}
	}
	for i := range lines {
		lines[i].Cut = mulDiv(lines[i].Capped, run.FactorNum, run.FactorDen)
		run.Cut += lines[i].Cut
	}
	for i := range lines {
		if run.Cut > budget {
			lines[i].Held = lines[i].Cut - mulDiv(lines[i].Cut, budget, run.Cut)
		}
		lines[i].Final = lines[i].Cut - lines[i].Held
		run.Held += lines[i].Held
		run.Final += lines[i].Final
	}
	return run, lines
}

// mulDiv is floor(a × b ÷ c) for a, b ≥ 0 and c > 0, without overflow.
func mulDiv(a, b, c int64) int64 {
	p := new(big.Int).Mul(big.NewInt(a), big.NewInt(b))
	return p.Quo(p, big.NewInt(c)).Int64()
}

// mulCmp compares a × b with c × d.
func mulCmp(a, b, c, d int64) int {
	x := new(big.Int).Mul(big.NewInt(a), big.NewInt(b))
	return x.Cmp(new(big.Int).Mul(big.NewInt(c), big.NewInt(d)))
}

// CloseAt is the earliest time month M may close: 02:00 Lao time on the 15th of M+1 (req. 13).
func CloseAt(month time.Time) time.Time {
	return time.Date(month.Year(), month.Month()+1, 15, 2, 0, 0, 0, earn.Lao)
}

// CloseTx is the close transaction; creatorcash/pgrepo implements it. Lock order (req. 17): the
// exclusive month lock first, then every creator's creators row in user_id order.
type CloseTx interface {
	LockMonthExclusive(ctx context.Context, month time.Time) error
	MonthClosed(ctx context.Context, month time.Time) (bool, error)
	// Creators reads every creator with a counted day in the month, in user_id byte order.
	Creators(ctx context.Context, month time.Time) ([]Creator, error)
	LockCreator(ctx context.Context, userID string) (bool, error)
	// WriteLine appends the month_close row, the line and, when Held > 0, the hold.
	WriteLine(ctx context.Context, month time.Time, l Line, at time.Time) error
	WriteRun(ctx context.Context, r Run) error
}

// CloseStore runs fn in one transaction.
type CloseStore interface {
	InTx(ctx context.Context, fn func(CloseTx) error) error
}

// ErrTooEarly: the month may not close yet.
var ErrTooEarly = errors.New("too early")

// Closer is cmd/creatorclose's service.
type Closer struct {
	store  CloseStore
	rates  Rates
	budget int64
	now    func() time.Time
}

func NewCloser(st CloseStore, r Rates, budget int64, now func() time.Time) *Closer {
	if now == nil {
		now = time.Now
	}
	return &Closer{store: st, rates: r, budget: budget, now: now}
}

// CloseResult is what the job logs.
type CloseResult struct {
	AlreadyClosed bool
	Run           Run
	Lines         []Line
}

// Close closes month (its first day) in one transaction: refused before CloseAt, a no-op when the
// run row exists (a re-run after success), else every line, month_close row and hold, then the
// run row.
func (c *Closer) Close(ctx context.Context, month time.Time) (CloseResult, error) {
	month = MonthOf(month)
	started := c.now().UTC()
	if at := CloseAt(month); started.Before(at) {
		return CloseResult{}, fmt.Errorf("%w: %s closes from %s (02:00 Lao time on the 15th)", ErrTooEarly, month.Format("2006-01"), at.Format(time.RFC3339))
	}
	var res CloseResult
	err := c.store.InTx(ctx, func(tx CloseTx) error {
		res = CloseResult{}
		if err := tx.LockMonthExclusive(ctx, month); err != nil {
			return err
		}
		closed, err := tx.MonthClosed(ctx, month)
		if err != nil || closed {
			res.AlreadyClosed = closed
			return err
		}
		creators, err := tx.Creators(ctx, month)
		if err != nil {
			return err
		}
		for _, cr := range creators {
			if _, err := tx.LockCreator(ctx, cr.UserID); err != nil {
				return err
			}
		}
		run, lines := Compute(creators, c.budget, c.rates)
		now := c.now().UTC()
		for _, l := range lines {
			if err := tx.WriteLine(ctx, month, l, now); err != nil {
				return err
			}
		}
		run.Month, run.StartedAt, run.FinishedAt = month, started, c.now().UTC()
		res.Run, res.Lines = run, lines
		return tx.WriteRun(ctx, run)
	})
	return res, err
}

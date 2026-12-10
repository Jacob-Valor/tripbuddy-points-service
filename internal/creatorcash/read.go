package creatorcash

import (
	"context"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// DayView is one decided post day as the app and staff see it (req. 19): the latest count, the
// decision and the post_day amount (the estimate; 0 when no row was written).
type DayView struct {
	PostID    string
	EarnDay   time.Time
	Metric    string
	Quantity  int64
	Revision  int64
	Outcome   string
	AmountLAK int64
}

// Hold is a creator_budget_holds row. Every hold is open until intent 0045 adds the request that
// decides it.
type Hold struct {
	ID        int64
	Month     time.Time
	UserID    string
	AmountLAK int64
	CreatedAt time.Time
}

// CreatorMonth is GET /creator-cash/months/{YYYY-MM} (req. 19): the days, the estimate, the
// estimate capped at the month's cap, and after the close the creator's line.
type CreatorMonth struct {
	Month          time.Time
	Days           []DayView
	Estimate       int64
	EstimateCapped int64
	Closed         bool  // the month has a run row
	Line           *Line // nil before the close, or when the creator had no counted day
}

// Reader is the read side; creatorcash/pgrepo implements it.
type Reader interface {
	Days(ctx context.Context, userID string, month time.Time) ([]DayView, error)
	Run(ctx context.Context, month time.Time) (Run, bool, error)
	Runs(ctx context.Context) ([]Run, error)
	Lines(ctx context.Context, month time.Time) ([]Line, error)
	Line(ctx context.Context, userID string, month time.Time) (Line, bool, error)
	// Holds lists holds, one creator's when userID is not empty.
	Holds(ctx context.Context, userID string) ([]Hold, error)
}

// Months serves the read routes. cap is CREATOR_MONTHLY_CAP_LAK, used until the month's run row
// stores its own.
type Months struct {
	r   Reader
	cap int64
}

func NewMonths(r Reader, rates Rates) *Months { return &Months{r: r, cap: rates.Cap} }

// ParseMonth reads a YYYY-MM path value as the month's first day.
func ParseMonth(raw string) (time.Time, error) {
	m, err := time.Parse("2006-01", raw)
	if err != nil {
		return time.Time{}, apperr.Validation("month must be YYYY-MM")
	}
	return m, nil
}

// Creator is one creator's month.
func (m *Months) Creator(ctx context.Context, userID string, month time.Time) (CreatorMonth, error) {
	days, err := m.r.Days(ctx, userID, month)
	if err != nil {
		return CreatorMonth{}, err
	}
	out := CreatorMonth{Month: month, Days: days}
	for _, d := range days {
		out.Estimate += d.AmountLAK
	}
	limit := m.cap
	run, closed, err := m.r.Run(ctx, month)
	if err != nil {
		return CreatorMonth{}, err
	}
	out.Closed = closed
	if closed {
		limit = run.Cap
		l, ok, err := m.r.Line(ctx, userID, month)
		if err != nil {
			return CreatorMonth{}, err
		}
		if ok {
			out.Line = &l
		}
	}
	out.EstimateCapped = min(out.Estimate, limit)
	return out, nil
}

// Close is a run row with its lines; ok is false when the month is not closed.
func (m *Months) Close(ctx context.Context, month time.Time) (Run, []Line, bool, error) {
	run, ok, err := m.r.Run(ctx, month)
	if err != nil || !ok {
		return Run{}, nil, false, err
	}
	lines, err := m.r.Lines(ctx, month)
	return run, lines, true, err
}

func (m *Months) Closes(ctx context.Context) ([]Run, error) { return m.r.Runs(ctx) }

func (m *Months) Holds(ctx context.Context, userID string) ([]Hold, error) {
	return m.r.Holds(ctx, userID)
}

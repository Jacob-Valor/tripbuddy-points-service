package creatorpoints

import (
	"context"
	"math"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// Source is one earning source: points paid, the count behind them and the rate that was applied.
type Source struct {
	Points int64 `json:"points"`
	Count  int64 `json:"count"`
	Rate   int64 `json:"rate"`
}

// Delta is a value and its change against the previous period; ChangePct is nil when there is none.
type Delta struct {
	Value     int64    `json:"value"`
	ChangePct *float64 `json:"changePct"`
}

type RangeStats struct {
	EarnedPoints    int64    `json:"earnedPoints"`
	EarnedChangePct *float64 `json:"earnedChangePct"`
	ComparedTo      *string  `json:"comparedTo"`
	Views           Source   `json:"views"`
	Clicks          Source   `json:"clicks"`
	CountedViews    Delta    `json:"countedViews"`
	ClicksToPlaces  Delta    `json:"clicksToPlaces"`
	ClickRate       float64  `json:"clickRate"`
	// NewFollowers is empty until the platform sends follower counts to this service.
	NewFollowers Delta `json:"newFollowers"`
}

type DailyPoints struct {
	Day         string `json:"day"`
	ViewPoints  int64  `json:"viewPoints"`
	ClickPoints int64  `json:"clickPoints"`
}

type PayoutDays struct {
	Min int `json:"min"`
	Max int `json:"max"`
}

type Overview struct {
	AvailablePoints  int64         `json:"availablePoints"`
	PendingPoints    int64         `json:"pendingPoints"`
	ActivityPoints   int64         `json:"activityPoints"`
	LAKPerPoint      int64         `json:"lakPerPoint"`
	MinCashOutPoints int64         `json:"minCashOutPoints"`
	PayoutDays       PayoutDays    `json:"payoutDays"`
	Range            RangeStats    `json:"range"`
	Daily            []DailyPoints `json:"daily"`
}

type window struct{ from, to time.Time }

const day = 24 * time.Hour

func midnight(t time.Time) time.Time {
	y, m, d := t.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// periods is the window of a range ("7d": the last 7 UTC days including today; "month": this UTC
// month so far; "all": everything), the window it is compared to (nil for all) and that window's label.
func periods(rng string, now time.Time) (cur window, prev *window, label string, err error) {
	today := midnight(now)
	switch rng {
	case "", "7d":
		cur = window{today.AddDate(0, 0, -6), today.AddDate(0, 0, 1)}
		p := window{today.AddDate(0, 0, -13), today.AddDate(0, 0, -6)}
		return cur, &p, p.from.Format("Jan 2") + "–" + p.to.Add(-day).Format("Jan 2"), nil
	case "month":
		first := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
		p := window{first.AddDate(0, -1, 0), first}
		return window{first, today.AddDate(0, 0, 1)}, &p, p.from.Format("Jan"), nil
	case "all":
		return window{time.Unix(0, 0).UTC(), today.AddDate(0, 0, 1)}, nil, "", nil
	}
	return window{}, nil, "", apperr.Validation("range must be 7d, month or all")
}

// changePct is the percent change of cur against prev, to one decimal; nil when prev is 0 (a
// percentage of nothing is undefined, so the app shows no change).
func changePct(cur, prev int64) *float64 {
	if prev == 0 {
		return nil
	}
	v := math.Round(float64(cur-prev)/float64(prev)*1000) / 10
	return &v
}

// ratio is clicks ÷ views clamped to 0..1, to four decimals.
func ratio(clicks, views int64) float64 {
	if views <= 0 {
		return 0
	}
	return math.Round(math.Min(1, float64(clicks)/float64(views))*10000) / 10000
}

func (s *Service) Overview(ctx context.Context, userID, rng string) (Overview, error) {
	now := s.now().UTC()
	cur, prev, label, err := periods(rng, now)
	if err != nil {
		return Overview{}, err
	}
	bal, err := s.repo.Balance(ctx, userID, now)
	if err != nil {
		return Overview{}, err
	}
	t, err := s.repo.Earned(ctx, userID, cur.from, cur.to)
	if err != nil {
		return Overview{}, err
	}
	rs := RangeStats{
		EarnedPoints:   t.Earned(),
		Views:          Source{t.ViewPoints, t.ViewCount, s.set.ViewPointsPer1000},
		Clicks:         Source{t.ClickPoints, t.ClickCount, s.set.ClickPoints},
		CountedViews:   Delta{Value: t.ViewCount},
		ClicksToPlaces: Delta{Value: t.ClickCount},
		ClickRate:      ratio(t.ClickCount, t.ViewCount),
	}
	if prev != nil {
		p, err := s.repo.Earned(ctx, userID, prev.from, prev.to)
		if err != nil {
			return Overview{}, err
		}
		rs.EarnedChangePct = changePct(t.Earned(), p.Earned())
		rs.CountedViews.ChangePct = changePct(t.ViewCount, p.ViewCount)
		rs.ClicksToPlaces.ChangePct = changePct(t.ClickCount, p.ClickCount)
		if rs.EarnedChangePct != nil {
			rs.ComparedTo = &label
		}
	}

	today := midnight(now)
	days, err := s.repo.EarnedByDay(ctx, userID, "", today.AddDate(0, 0, -6), today.AddDate(0, 0, 1))
	if err != nil {
		return Overview{}, err
	}
	return Overview{
		AvailablePoints: bal.Available, PendingPoints: bal.Pending, ActivityPoints: bal.Activity,
		LAKPerPoint: s.set.LAKPerPoint, MinCashOutPoints: s.set.MinCashOutPoints,
		PayoutDays: PayoutDays{s.set.PayoutDaysMin, s.set.PayoutDaysMax},
		Range:      rs,
		Daily:      fillDaily(today.AddDate(0, 0, -6), 7, days),
	}, nil
}

// fillDaily is n UTC days from start, oldest first, with zero days filled in.
func fillDaily(start time.Time, n int, rows []DayTotal) []DailyPoints {
	out := make([]DailyPoints, n)
	idx := make(map[string]int, n)
	for i := range out {
		d := start.AddDate(0, 0, i).Format("2006-01-02")
		out[i].Day, idx[d] = d, i
	}
	for _, r := range rows {
		i, ok := idx[r.Day]
		switch {
		case !ok:
		case r.Source == "views":
			out[i].ViewPoints += r.Points
		case r.Source == "clicks":
			out[i].ClickPoints += r.Points
		}
	}
	return out
}

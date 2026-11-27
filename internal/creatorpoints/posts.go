package creatorpoints

import (
	"context"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

const maxPosts = 200

// Post metadata (title, kind, thumbnail, place, duration) lives in tripbuddy-backend, not here.
// Until the platform sends it, the title is empty, the kind is "post" and the media fields are null.
type PostPoints struct {
	PostID       string  `json:"postId"`
	Title        string  `json:"title"`
	Kind         string  `json:"kind"`
	ThumbnailURL *string `json:"thumbnailUrl"`
	Views        int64   `json:"views"`
	Clicks       int64   `json:"clicks"`
	Points       int64   `json:"points"`
}

type PostsResponse struct {
	Items []PostPoints `json:"items"`
	Total int          `json:"total"`
}

type ShareRow struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Value int64  `json:"value"`
}

type DailyViews struct {
	Day   string `json:"day"`
	Views int64  `json:"views"`
}

type NotCounted struct {
	TooShort   int64 `json:"tooShort"`
	SameViewer int64 `json:"sameViewer"`
	Own        int64 `json:"own"`
}

type Audience struct {
	Tourists int64 `json:"tourists"`
	Locals   int64 `json:"locals"`
}

// ReelInsights is the contract's ReelInsights. Fields the platform does not send yet (watch time,
// not-counted reasons, view sources, click targets, audience, media metadata) are zero or empty.
type ReelInsights struct {
	PostID           string       `json:"postId"`
	Title            string       `json:"title"`
	Kind             string       `json:"kind"`
	ThumbnailURL     *string      `json:"thumbnailUrl"`
	DurationSeconds  *int         `json:"durationSeconds"`
	PostedAt         time.Time    `json:"postedAt"`
	PlaceName        *string      `json:"placeName"`
	Points           int64        `json:"points"`
	LAKPerPoint      int64        `json:"lakPerPoint"`
	MinWatchSeconds  int          `json:"minWatchSeconds"`
	PendingPoints    int64        `json:"pendingPoints"`
	Views            Source       `json:"views"`
	Clicks           Source       `json:"clicks"`
	DailyViews       []DailyViews `json:"dailyViews"`
	CountedViews     int64        `json:"countedViews"`
	NotCountedViews  int64        `json:"notCountedViews"`
	NotCounted       NotCounted   `json:"notCounted"`
	AvgWatchSeconds  int          `json:"avgWatchSeconds"`
	CompletionRate   float64      `json:"completionRate"`
	ClicksWentTo     []ShareRow   `json:"clicksWentTo"`
	ClickRate        float64      `json:"clickRate"`
	AverageClickRate float64      `json:"averageClickRate"`
	ViewSources      []ShareRow   `json:"viewSources"`
	Audience         Audience     `json:"audience"`
}

func (s *Service) Posts(ctx context.Context, userID, sort, rng string) (PostsResponse, error) {
	switch sort {
	case "":
		sort = "points"
	case "points", "views", "clicks":
	default:
		return PostsResponse{}, apperr.Validation("sort must be points, views or clicks")
	}
	cur, _, _, err := periods(rng, s.now().UTC())
	if err != nil {
		return PostsResponse{}, err
	}
	rows, total, err := s.repo.Posts(ctx, userID, cur.from, cur.to, sort, maxPosts)
	if err != nil {
		return PostsResponse{}, err
	}
	out := PostsResponse{Items: make([]PostPoints, 0, len(rows)), Total: total}
	for _, r := range rows {
		out.Items = append(out.Items, PostPoints{PostID: r.PostID, Kind: "post", Views: r.Views, Clicks: r.Clicks, Points: r.Points})
	}
	return out, nil
}

func (s *Service) Insights(ctx context.Context, userID, postID string) (ReelInsights, error) {
	now := s.now().UTC()
	p, err := s.repo.Post(ctx, userID, postID, now)
	if err != nil {
		return ReelInsights{}, err
	}
	if p == nil {
		return ReelInsights{}, apperr.New(apperr.NotFound, "POST_NOT_FOUND", "No creator points for this post")
	}
	posted := midnight(p.PostedAt)
	days, err := s.repo.EarnedByDay(ctx, userID, postID, posted, posted.AddDate(0, 0, 14))
	if err != nil {
		return ReelInsights{}, err
	}
	all, err := s.repo.Earned(ctx, userID, time.Unix(0, 0).UTC(), midnight(now).AddDate(0, 0, 1))
	if err != nil {
		return ReelInsights{}, err
	}
	daily := make([]DailyViews, 14)
	for i := range daily {
		daily[i].Day = posted.AddDate(0, 0, i).Format("2006-01-02")
	}
	for _, d := range days {
		if d.Source != "views" {
			continue
		}
		for i := range daily {
			if daily[i].Day == d.Day {
				daily[i].Views += d.Count
			}
		}
	}
	return ReelInsights{
		PostID: postID, Kind: "post", PostedAt: p.PostedAt.UTC(),
		Points: p.Earned(), LAKPerPoint: s.set.LAKPerPoint, MinWatchSeconds: s.set.MinWatchSeconds,
		PendingPoints: p.Pending,
		Views:         Source{p.ViewPoints, p.ViewCount, s.set.ViewPointsPer1000},
		Clicks:        Source{p.ClickPoints, p.ClickCount, s.set.ClickPoints},
		DailyViews:    daily, CountedViews: p.ViewCount,
		ClicksWentTo: []ShareRow{}, ViewSources: []ShareRow{},
		ClickRate: ratio(p.ClickCount, p.ViewCount), AverageClickRate: ratio(all.ClickCount, all.ViewCount),
	}, nil
}

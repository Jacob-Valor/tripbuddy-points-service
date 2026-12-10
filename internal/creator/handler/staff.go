// Package handler is the creators' staff routes (cmd/admin, behind auth.StaffGuard, bp.read):
// read-only creator eligibility (intent 0041).
package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/creator"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
)

// Creators is what the routes need from creator.Staff.
type Creators interface {
	Today() time.Time
	List(ctx context.Context, f creator.Filter, day time.Time) ([]creator.Creator, error)
	Get(ctx context.Context, userID string, day time.Time) (creator.Creator, []creator.Snapshot, bool, error)
}

type Staff struct {
	Creators Creators
	Log      *slog.Logger
}

type todayView struct {
	Date     string `json:"date"`
	Eligible bool   `json:"eligible"`
	Basis    string `json:"basis"`
	Reason   string `json:"reason"`
}

type targetView struct {
	Month           string `json:"month"`
	Met             bool   `json:"met"`
	Followers       int64  `json:"followers"`
	FollowersTarget int64  `json:"followers_target"`
	Views30d        int64  `json:"views_30d"`
	ViewsTarget     int64  `json:"views_target"`
}

type creatorView struct {
	UserID             string      `json:"user_id"`
	Version            int64       `json:"version"`
	Today              todayView   `json:"today"`
	PayoutReady        bool        `json:"payout_ready"`
	PayoutReadyFirstAt *time.Time  `json:"payout_ready_first_at"`
	FoundingFrom       *string     `json:"founding_from"`
	FoundingUntil      *string     `json:"founding_until"`
	Target             *targetView `json:"target"`
	UpdatedAt          time.Time   `json:"updated_at"`
}

type snapshotView struct {
	Version       int64       `json:"version"`
	EffectiveOn   string      `json:"effective_on"`
	OccurredAt    time.Time   `json:"occurred_at"`
	ReceivedAt    time.Time   `json:"received_at"`
	EventID       string      `json:"event_id"`
	PayoutReady   bool        `json:"payout_ready"`
	FoundingFrom  *string     `json:"founding_from"`
	FoundingUntil *string     `json:"founding_until"`
	Target        *targetView `json:"target"`
}

type detailView struct {
	creatorView
	History []snapshotView `json:"history"`
}

func (h Staff) List(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := creator.Filter{Basis: q.Get("basis")}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			httpx.Fail(w, r, h.Log, apperr.Validation("limit must be a whole number"))
			return
		}
		f.Limit = n
	}
	if v := q.Get("payout_ready"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil || (v != "true" && v != "false") {
			httpx.Fail(w, r, h.Log, apperr.Validation("payout_ready must be true or false"))
			return
		}
		f.PayoutReady = &b
	}
	day := h.Creators.Today()
	list, err := h.Creators.List(r.Context(), f, day)
	if err != nil {
		httpx.Fail(w, r, h.Log, failure(err))
		return
	}
	out := make([]creatorView, 0, len(list))
	for _, c := range list {
		out = append(out, view(c, day))
	}
	httpx.WriteSuccess(w, r, http.StatusOK, out, "Creators retrieved successfully")
}

func (h Staff) Get(w http.ResponseWriter, r *http.Request) {
	// chi hands over the raw path segment when the client escaped it (RawPath).
	userID, err := url.PathUnescape(chi.URLParam(r, "user_id"))
	if err != nil {
		httpx.Fail(w, r, h.Log, apperr.Validation("user_id is not a valid path segment"))
		return
	}
	day := h.Creators.Today()
	c, history, ok, err := h.Creators.Get(r.Context(), userID, day)
	if err != nil {
		httpx.Fail(w, r, h.Log, failure(err))
		return
	}
	if !ok {
		httpx.Fail(w, r, h.Log, apperr.New(apperr.NotFound, "NOT_FOUND", "Creator not found"))
		return
	}
	d := detailView{creatorView: view(c, day), History: make([]snapshotView, 0, len(history))}
	for _, s := range history {
		d.History = append(d.History, snapshotView{
			Version: s.Version, EffectiveOn: s.EffectiveOn.Format(time.DateOnly), OccurredAt: s.OccurredAt, ReceivedAt: s.ReceivedAt,
			EventID: s.EventID, PayoutReady: s.PayoutReady, FoundingFrom: dateStr(s.FoundingFrom), FoundingUntil: dateStr(s.FoundingUntil),
			Target: targetOf(s.Target),
		})
	}
	httpx.WriteSuccess(w, r, http.StatusOK, d, "Creator retrieved successfully")
}

// view: today's status from the snapshot in force today; the rest from the highest version.
func view(c creator.Creator, day time.Time) creatorView {
	e := creator.EligibleOn(c.InForce, day)
	return creatorView{
		UserID: c.UserID, Version: c.Version,
		Today:       todayView{Date: day.Format(time.DateOnly), Eligible: e.Eligible, Basis: e.Basis, Reason: e.Reason},
		PayoutReady: c.PayoutReady, PayoutReadyFirstAt: c.PayoutReadyFirstAt,
		FoundingFrom: dateStr(c.Latest.FoundingFrom), FoundingUntil: dateStr(c.Latest.FoundingUntil),
		Target: targetOf(c.Latest.Target), UpdatedAt: c.UpdatedAt,
	}
}

func targetOf(t *creator.Target) *targetView {
	if t == nil {
		return nil
	}
	return &targetView{Month: t.Month.Format("2006-01"), Met: t.Met, Followers: t.Followers, FollowersTarget: t.FollowersTarget,
		Views30d: t.Views30d, ViewsTarget: t.ViewsTarget}
}

func dateStr(t *time.Time) *string {
	if t == nil {
		return nil
	}
	return new(t.Format(time.DateOnly))
}

func failure(err error) error {
	var bad *creator.Invalid
	if errors.As(err, &bad) {
		return apperr.Validation(bad.Msg)
	}
	return err
}

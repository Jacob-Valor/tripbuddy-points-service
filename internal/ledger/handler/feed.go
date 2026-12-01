package handler

import (
	"net/http"

	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
)

type feedPage struct {
	Items     []ledger.FeedItem `json:"items"`
	NextAfter int64             `json:"next_after"`
}

// GetFeed serves the backend's pull feed: ledger entries after a cursor, signed with EVENTS_SECRET
// (the same caller as the event relay; the signature covers the query too).
func (h Public) GetFeed(w http.ResponseWriter, r *http.Request) {
	after, err := httpx.QueryInt(r, "after", 64)
	if err != nil {
		httpx.WriteError(w, r, httpx.FieldErr("after", "after must be a whole number"))
		return
	}
	limit, err := httpx.QueryInt(r, "limit", 32)
	if err != nil {
		httpx.WriteError(w, r, httpx.FieldErr("limit", "limit must be a whole number"))
		return
	}
	items, err := h.Ledger.Feed(r.Context(), after, int(limit))
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	page := feedPage{Items: items, NextAfter: after}
	if page.Items == nil {
		page.Items = []ledger.FeedItem{}
	}
	if n := len(items); n > 0 {
		page.NextAfter = items[n-1].ID
	}
	httpx.WriteSuccess(w, r, http.StatusOK, page, "Feed retrieved successfully")
}

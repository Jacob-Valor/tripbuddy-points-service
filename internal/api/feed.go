package api

import (
	"net/http"
	"strconv"

	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
)

type feedPage struct {
	Items     []ledger.FeedItem `json:"items"`
	NextAfter int64             `json:"next_after"`
}

// getFeed serves the backend's pull feed: ledger entries after a cursor, signed with EVENTS_SECRET
// (the same trust as the event relay; the query is not signed, and the feed is read-only).
func (s *server) getFeed(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.readSigned(w, r, s.EventsSecret); !ok {
		return
	}
	after, err := queryInt(r, "after", 64)
	if err != nil {
		httpx.WriteError(w, r, validation("after", "after must be a whole number"))
		return
	}
	limit, err := queryInt(r, "limit", 32)
	if err != nil {
		httpx.WriteError(w, r, validation("limit", "limit must be a whole number"))
		return
	}
	items, err := s.Ledger.Feed(r.Context(), after, int(limit))
	if err != nil {
		s.writeDomainError(w, r, err)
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

// queryInt reads an optional whole-number query value; absent means 0.
func queryInt(r *http.Request, name string, bits int) (int64, error) {
	v := r.URL.Query().Get(name)
	if v == "" {
		return 0, nil
	}
	return strconv.ParseInt(v, 10, bits)
}

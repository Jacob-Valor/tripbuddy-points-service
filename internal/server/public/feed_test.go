package public_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

type feedLedger struct {
	fakeLedger
	after   int64
	limit   int
	items   []ledger.FeedItem
	feedErr error
}

func (f *feedLedger) Feed(_ context.Context, after int64, limit int) ([]ledger.FeedItem, error) {
	f.after, f.limit = after, limit
	return f.items, f.feedErr
}

func TestFeedReturnsItemsAndNextCursor(t *testing.T) {
	f := &feedLedger{items: []ledger.FeedItem{
		{ID: 7, Type: "points.earned", UserID: "u1", Amount: 10, CreatedAt: now},
		{ID: 9, Type: "points.taken_back", UserID: "u1", Amount: -10, CreatedAt: now},
	}}
	res, body := serve(newServer(f), adminRequest(http.MethodGet, "/internal/v1/feed?after=6&limit=50", "", eventsSecret, now))
	if res.Code != http.StatusOK {
		t.Fatalf("%d %v", res.Code, body)
	}
	if f.after != 6 || f.limit != 50 {
		t.Errorf("called with after=%d limit=%d", f.after, f.limit)
	}
	data := body["data"].(map[string]any)
	if data["next_after"] != float64(9) || len(data["items"].([]any)) != 2 {
		t.Errorf("data = %v", data)
	}
	item := data["items"].([]any)[0].(map[string]any)
	if item["created_at"] != "2026-11-23T03:00:00Z" || item["type"] != "points.earned" {
		t.Errorf("item = %v", item)
	}
}

func TestFeedEmptyPageKeepsCursor(t *testing.T) {
	f := &feedLedger{}
	res, body := serve(newServer(f), adminRequest(http.MethodGet, "/internal/v1/feed?after=42", "", eventsSecret, now))
	if res.Code != http.StatusOK {
		t.Fatalf("%d %v", res.Code, body)
	}
	data := body["data"].(map[string]any)
	if data["next_after"] != float64(42) || len(data["items"].([]any)) != 0 || f.limit != 0 {
		t.Errorf("data = %v limit = %d", data, f.limit)
	}
}

func TestFeedRejects(t *testing.T) {
	tests := []struct {
		name   string
		req    *http.Request
		status int
		code   string
	}{
		{"query changed after signing", func() *http.Request {
			r := adminRequest(http.MethodGet, "/internal/v1/feed?after=6", "", eventsSecret, now)
			tampered := httptest.NewRequest(http.MethodGet, "/internal/v1/feed?after=0", nil)
			tampered.Header = r.Header.Clone()
			return tampered
		}(), 401, "INVALID_SIGNATURE"},
		{"admin secret", adminRequest(http.MethodGet, "/internal/v1/feed", "", adminSecret, now), 401, "INVALID_SIGNATURE"},
		{"bad after", adminRequest(http.MethodGet, "/internal/v1/feed?after=x", "", eventsSecret, now), 422, "VALIDATION_ERROR"},
		{"bad limit", adminRequest(http.MethodGet, "/internal/v1/feed?limit=1.5", "", eventsSecret, now), 422, "VALIDATION_ERROR"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res, body := serve(newServer(&feedLedger{}), tc.req)
			assertError(t, res, body, tc.status, tc.code)
		})
	}
}

func TestFeedBusinessErrorIs422(t *testing.T) {
	f := &feedLedger{feedErr: apperr.Validation("limit must be between 1 and 500")}
	res, body := serve(newServer(f), adminRequest(http.MethodGet, "/internal/v1/feed?limit=600", "", eventsSecret, now))
	assertError(t, res, body, 422, "VALIDATION_ERROR")
}

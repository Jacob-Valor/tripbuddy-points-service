package api

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/creatorpoints"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
)

// CreatorPoints is the creatorpoints.Service surface the routes use (intent 0016).
type CreatorPoints interface {
	Overview(ctx context.Context, userID, rng string) (creatorpoints.Overview, error)
	Posts(ctx context.Context, userID, sort, rng string) (creatorpoints.PostsResponse, error)
	Insights(ctx context.Context, userID, postID string) (creatorpoints.ReelInsights, error)
	PayoutAccount(ctx context.Context, userID string) (*creatorpoints.Account, error)
	CashOuts(ctx context.Context, userID string) ([]creatorpoints.CashOut, error)
	CashOut(ctx context.Context, userID, id string) (creatorpoints.CashOut, error)
	RequestCashOut(ctx context.Context, userID string, in creatorpoints.CashOutInput) (creatorpoints.CashOut, bool, error)
}

// maxCashOutBody bounds the one small JSON body the creator routes read.
const maxCashOutBody = 4 << 10

// Creator routes answer bare bodies (contract: no success envelope); errors keep the shared envelope.
func (s *server) creatorRoutes(r chi.Router) {
	r.Use(s.requireUser)
	r.Get("/overview", s.creatorOverview)
	r.Get("/posts", s.creatorPosts)
	r.Get("/posts/{postId}/insights", s.creatorInsights)
	r.Get("/payout-account", s.creatorPayoutAccount)
	r.Get("/cash-outs", s.creatorCashOuts)
	r.Get("/cash-outs/{id}", s.creatorCashOut)
	r.Post("/cash-outs", s.creatorRequestCashOut)
}

func (s *server) reply(w http.ResponseWriter, r *http.Request, v any, err error) {
	if err != nil {
		httpx.Fail(w, r, s.Log, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

func (s *server) creatorOverview(w http.ResponseWriter, r *http.Request) {
	v, err := s.Creator.Overview(r.Context(), userID(r.Context()), r.URL.Query().Get("range"))
	s.reply(w, r, v, err)
}

func (s *server) creatorPosts(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	v, err := s.Creator.Posts(r.Context(), userID(r.Context()), q.Get("sort"), q.Get("range"))
	s.reply(w, r, v, err)
}

func (s *server) creatorInsights(w http.ResponseWriter, r *http.Request) {
	v, err := s.Creator.Insights(r.Context(), userID(r.Context()), chi.URLParam(r, "postId"))
	s.reply(w, r, v, err)
}

func (s *server) creatorPayoutAccount(w http.ResponseWriter, r *http.Request) {
	a, err := s.Creator.PayoutAccount(r.Context(), userID(r.Context()))
	s.reply(w, r, struct {
		Account *creatorpoints.Account `json:"account"`
	}{a}, err)
}

func (s *server) creatorCashOuts(w http.ResponseWriter, r *http.Request) {
	items, err := s.Creator.CashOuts(r.Context(), userID(r.Context()))
	s.reply(w, r, struct {
		Items []creatorpoints.CashOut `json:"items"`
	}{items}, err)
}

func (s *server) creatorCashOut(w http.ResponseWriter, r *http.Request) {
	v, err := s.Creator.CashOut(r.Context(), userID(r.Context()), chi.URLParam(r, "id"))
	s.reply(w, r, v, err)
}

func (s *server) creatorRequestCashOut(w http.ResponseWriter, r *http.Request) {
	body := struct {
		Points         *int64 `json:"points"`
		AccountID      string `json:"accountId"`
		IdempotencyKey string `json:"idempotencyKey"`
	}{}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxCashOutBody)).Decode(&body); err != nil || body.Points == nil {
		httpx.Fail(w, r, s.Log, apperr.Validation("Body must be {points, accountId, idempotencyKey}"))
		return
	}
	in := creatorpoints.CashOutInput{Points: *body.Points, AccountID: body.AccountID, IdempotencyKey: body.IdempotencyKey}
	v, replayed, err := s.Creator.RequestCashOut(r.Context(), userID(r.Context()), in)
	if err != nil {
		httpx.Fail(w, r, s.Log, err)
		return
	}
	status := http.StatusCreated
	if replayed {
		status = http.StatusOK
	}
	httpx.WriteJSON(w, status, v)
}

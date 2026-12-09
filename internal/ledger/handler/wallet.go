// Package handler is the ledger's HTTP routes: the signed event intake and pull feed and the app
// user's wallet (Public, cmd/api), and the staff wallet lookup (Staff, cmd/admin). The routers in
// internal/server mount them behind their guards.
package handler

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/paperplanehq/tripbuddy-points-service/internal/auth"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
)

// Ledger is what the public routes need from ledger.Service.
type Ledger interface {
	HandleEvent(ctx context.Context, ev ledger.Event, raw []byte) (ledger.EventResult, error)
	Wallet(ctx context.Context, userID string) (ledger.WalletView, error)
	Feed(ctx context.Context, after int64, limit int) ([]ledger.FeedItem, error)
	Streak(ctx context.Context, userID string) (ledger.StreakView, error)
	StreakReminders(ctx context.Context, after string, limit int) (ledger.ReminderPage, error)
}

// Public serves the routes cmd/api exposes: the event intake and feed (signed) and the wallet (user token).
type Public struct {
	Ledger Ledger
	Log    *slog.Logger
}

// GetWallet answers the signed-in user's own wallet (auth.RequireUser).
func (h Public) GetWallet(w http.ResponseWriter, r *http.Request) {
	v, err := h.Ledger.Wallet(r.Context(), auth.UserID(r.Context()))
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, v, "Wallet retrieved successfully")
}

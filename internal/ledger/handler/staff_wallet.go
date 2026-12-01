package handler

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
)

// Wallets is what the staff wallet lookup needs from ledger.Service.
type Wallets interface {
	Wallet(ctx context.Context, userID string) (ledger.WalletView, error)
	UserEntries(ctx context.Context, userID string, before int64, limit int) ([]ledger.FeedEntry, error)
}

// Staff serves the ledger's staff route (cmd/admin, behind auth.StaffGuard).
type Staff struct {
	Wallets Wallets
	Log     *slog.Logger
}

// walletPage is a wallet and one page of its entries, newest first; NextBefore is set only when
// older entries exist, so a client pages while it is present.
type walletPage struct {
	ledger.WalletView
	Entries    []ledger.FeedEntry `json:"entries"`
	NextBefore int64              `json:"next_before,omitempty"`
}

// walletPageSize is the staff wallet page: the ledger's own default page, so UserEntries and this
// handler can never disagree about it.
const walletPageSize = ledger.DefaultEntriesLimit

func (h Staff) GetWallet(w http.ResponseWriter, r *http.Request) {
	var before int64
	if v := r.URL.Query().Get("before"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			httpx.Fail(w, r, h.Log, apperr.Validation("before must be an entry id"))
			return
		}
		before = n
	}
	userID := chi.URLParam(r, "userID")
	view, err := h.Wallets.Wallet(r.Context(), userID)
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	entries, err := h.Wallets.UserEntries(r.Context(), userID, before, walletPageSize+1)
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	page := walletPage{WalletView: view, Entries: entries}
	if len(entries) > walletPageSize {
		page.Entries = entries[:walletPageSize]
		page.NextBefore = page.Entries[walletPageSize-1].ID
	}
	if page.Entries == nil {
		page.Entries = []ledger.FeedEntry{}
	}
	httpx.WriteSuccess(w, r, http.StatusOK, page, "Wallet retrieved successfully")
}

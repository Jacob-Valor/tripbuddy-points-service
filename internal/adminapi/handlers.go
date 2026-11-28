package adminapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/adjust"
	"github.com/paperplanehq/tripbuddy-points-service/internal/killswitch"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
)

// decodeJSON reads a small JSON body strictly: unknown fields (an actor id, say) are refused.
func decodeJSON(w http.ResponseWriter, r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, MaxBody))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

var errBadBody = apperr.Validation("Body is not valid JSON for this request")

// decode is decodeJSON that answers a bad body itself; an empty body is a bad body.
func (s *server) decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := decodeJSON(w, r, v); err != nil {
		httpx.Fail(w, r, s.Log, errBadBody)
		return false
	}
	return true
}

func (s *server) listAdjustments(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var limit int
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			httpx.Fail(w, r, s.Log, apperr.Validation("limit must be a whole number"))
			return
		}
		limit = n
	}
	list, err := s.Adjustments.List(r.Context(), adjust.Filter{Status: q.Get("status"), UserID: q.Get("user_id"), Limit: limit})
	if err != nil {
		httpx.Fail(w, r, s.Log, err)
		return
	}
	if list == nil {
		list = []adjust.Request{}
	}
	httpx.WriteSuccess(w, r, http.StatusOK, list, "Adjustments retrieved successfully")
}

func (s *server) getAdjustment(w http.ResponseWriter, r *http.Request) {
	a, err := s.Adjustments.Get(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, r, s.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, a, "Adjustment retrieved successfully")
}

type createBody struct {
	UserID string `json:"user_id"`
	Amount int    `json:"amount"`
	Reason string `json:"reason"`
}

func (s *server) createAdjustment(w http.ResponseWriter, r *http.Request) {
	var b createBody
	if !s.decode(w, r, &b) {
		return
	}
	a, err := s.Adjustments.Request(r.Context(), adjust.NewRequest{UserID: b.UserID, Amount: b.Amount, Reason: b.Reason, RequestedBy: claims(r).Subject})
	if err != nil {
		httpx.Fail(w, r, s.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusCreated, a, "Adjustment recorded")
}

// approveAdjustment takes no input; an empty body and {} are the same, anything else is refused.
func (s *server) approveAdjustment(w http.ResponseWriter, r *http.Request) {
	var b struct{}
	if err := decodeJSON(w, r, &b); err != nil && !errors.Is(err, io.EOF) {
		httpx.Fail(w, r, s.Log, errBadBody)
		return
	}
	a, err := s.Adjustments.Approve(r.Context(), chi.URLParam(r, "id"), claims(r).Subject)
	if err != nil {
		httpx.Fail(w, r, s.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, a, "Adjustment approved")
}

type reasonBody struct {
	Reason string `json:"reason"`
}

func (s *server) rejectAdjustment(w http.ResponseWriter, r *http.Request) {
	var b reasonBody
	if !s.decode(w, r, &b) {
		return
	}
	a, err := s.Adjustments.Reject(r.Context(), chi.URLParam(r, "id"), claims(r).Subject, b.Reason)
	if err != nil {
		httpx.Fail(w, r, s.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, a, "Adjustment rejected")
}

func (s *server) listKillSwitches(w http.ResponseWriter, r *http.Request) {
	list, err := s.KillSwitches.List(r.Context())
	if err != nil {
		httpx.Fail(w, r, s.Log, err)
		return
	}
	if list == nil {
		list = []killswitch.Switch{}
	}
	httpx.WriteSuccess(w, r, http.StatusOK, list, "Kill switches retrieved successfully")
}

type switchBody struct {
	Off    *bool  `json:"off"`
	Reason string `json:"reason"`
}

// putKillSwitch records the change in kill_switch_changes (the switch audit) with the token's subject.
// Turning a feature back on needs a fresh sign-in (step-up, ID13); stopping one never does, so an
// abuse wave can always be cut off.
func (s *server) putKillSwitch(w http.ResponseWriter, r *http.Request) {
	var b switchBody
	if !s.decode(w, r, &b) {
		return
	}
	if b.Off == nil {
		httpx.Fail(w, r, s.Log, apperr.Validation("off is required"))
		return
	}
	if !*b.Off {
		if err := s.freshAuth(r); err != nil {
			httpx.Fail(w, r, s.Log, err)
			return
		}
	}
	sw, err := s.KillSwitches.Set(r.Context(), killswitch.Change{Key: chi.URLParam(r, "key"), Off: *b.Off, Reason: b.Reason, ActorID: claims(r).Subject})
	if err != nil {
		httpx.Fail(w, r, s.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, sw, "Kill switch updated")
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

func (s *server) getWallet(w http.ResponseWriter, r *http.Request) {
	var before int64
	if v := r.URL.Query().Get("before"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			httpx.Fail(w, r, s.Log, apperr.Validation("before must be an entry id"))
			return
		}
		before = n
	}
	userID := chi.URLParam(r, "userID")
	view, err := s.Wallets.Wallet(r.Context(), userID)
	if err != nil {
		httpx.Fail(w, r, s.Log, err)
		return
	}
	entries, err := s.Wallets.UserEntries(r.Context(), userID, before, walletPageSize+1)
	if err != nil {
		httpx.Fail(w, r, s.Log, err)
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

type alertView struct {
	ID       int64     `json:"id"`
	Rule     string    `json:"rule"`
	Severity string    `json:"severity"`
	Summary  string    `json:"summary"`
	OpenedAt time.Time `json:"opened_at"`
	AckedBy  string    `json:"acked_by,omitempty"`
	Resolved bool      `json:"resolved"`
}

func (s *server) listAlerts(w http.ResponseWriter, r *http.Request) {
	alerts, err := s.Alerts.ActiveAlerts(r.Context())
	if err != nil {
		httpx.Fail(w, r, s.Log, err)
		return
	}
	out := make([]alertView, 0, len(alerts))
	for _, a := range alerts {
		out = append(out, alertView{ID: a.ID, Rule: a.Rule, Severity: string(a.Severity), Summary: a.Summary,
			OpenedAt: a.OpenedAt.UTC(), AckedBy: a.AckedBy, Resolved: !a.ResolvedAt.IsZero()})
	}
	httpx.WriteSuccess(w, r, http.StatusOK, out, "Alerts retrieved successfully")
}
